package stream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type hlsSegment struct {
	uri      string
	sequence int64
}

type hlsMediaPlaylist struct {
	targetDuration float64
	segments       []hlsSegment
	mapURI         string
	endList        bool
}

const maxHLSHeaderSize = 64 << 20

func recordHLS(ctx context.Context, src Source, basePath string, partSizeLimit int64, onStart func(path string)) ([]string, error) {
	if src.URL == nil {
		return nil, errors.New("直播流地址为空")
	}
	client := &http.Client{}
	mediaURL := src.URL
	playlist, err := fetchMediaPlaylist(ctx, client, src, mediaURL)
	for depth := 0; err == nil && len(playlist.segments) == 0 && !playlist.endList && depth < 3; depth++ {
		// 可能是主播放列表, 选择最高码率变体.
		variant, ok, verr := fetchVariant(ctx, client, src, mediaURL)
		if verr != nil {
			err = verr
			break
		}
		if !ok {
			break
		}
		mediaURL = variant
		playlist, err = fetchMediaPlaylist(ctx, client, src, mediaURL)
	}
	if err != nil {
		return nil, err
	}

	ext := detectHLSExtension(playlist)
	writer := newSegmentWriter(basePath, ext, partSizeLimit, onStart)
	defer writer.Close()

	var lastSequence int64 = -1
	writtenMap := ""
	failures := 0
	for {
		if ctx.Err() != nil {
			return writer.Paths(), nil
		}
		if playlist.mapURI != "" && playlist.mapURI != writtenMap {
			data, err := fetchBytes(ctx, client, src, playlist.mapURI)
			if err != nil {
				return writer.Paths(), fmt.Errorf("下载 HLS 初始化分片失败: %w", err)
			}
			if err := writer.SetHeader(data); err != nil {
				return writer.Paths(), err
			}
			writtenMap = playlist.mapURI
		}
		for _, segment := range playlist.segments {
			if segment.sequence <= lastSequence {
				continue
			}
			segmentPath, segmentSize, err := fetchSegment(ctx, client, src, segment.uri, filepath.Dir(basePath))
			if err != nil {
				return writer.Paths(), fmt.Errorf("下载 HLS 分片失败: %w", err)
			}
			writeErr := writer.WriteFile(segmentPath, segmentSize)
			if err := os.Remove(segmentPath); err != nil {
				writeErr = errors.Join(writeErr, err)
			}
			if writeErr != nil {
				return writer.Paths(), writeErr
			}
			lastSequence = segment.sequence
		}
		if playlist.endList {
			return writer.Paths(), nil
		}
		wait := time.Duration(playlist.targetDuration*500) * time.Millisecond
		if wait < time.Second {
			wait = 2 * time.Second
		}
		if wait > 5*time.Second {
			wait = 5 * time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return writer.Paths(), nil
		case <-timer.C:
		}
		next, err := fetchMediaPlaylist(ctx, client, src, mediaURL)
		if err != nil {
			failures++
			if failures >= 3 {
				return writer.Paths(), err
			}
			continue
		}
		failures = 0
		playlist = next
	}
}

func fetchVariant(ctx context.Context, client *http.Client, src Source, playlistURL *url.URL) (*url.URL, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, finalURL, err := fetchPlaylistBody(ctx, client, src, playlistURL)
	if err != nil {
		return nil, false, err
	}
	lines := splitLines(body)
	bestBandwidth := -1
	var bestURI string
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			continue
		}
		bandwidth := parseAttributeInt(line, "BANDWIDTH")
		j := i + 1
		for j < len(lines) && (strings.TrimSpace(lines[j]) == "" || strings.HasPrefix(strings.TrimSpace(lines[j]), "#")) {
			j++
		}
		if j >= len(lines) {
			break
		}
		uri := strings.TrimSpace(lines[j])
		if bandwidth > bestBandwidth {
			bestBandwidth = bandwidth
			bestURI = uri
		}
		i = j
	}
	if bestURI == "" {
		return nil, false, nil
	}
	resolved, err := finalURL.Parse(bestURI)
	if err != nil {
		return nil, false, err
	}
	return resolved, true, nil
}

func fetchMediaPlaylist(ctx context.Context, client *http.Client, src Source, playlistURL *url.URL) (*hlsMediaPlaylist, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, finalURL, err := fetchPlaylistBody(ctx, client, src, playlistURL)
	if err != nil {
		return nil, err
	}
	lines := splitLines(body)
	playlist := &hlsMediaPlaylist{}
	var hasMediaSequence bool
	var mediaSequence int64
	var nextIsSegment bool
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if nextIsSegment {
			if !strings.HasPrefix(line, "#") {
				resolved, err := finalURL.Parse(line)
				if err != nil {
					return nil, err
				}
				seq := mediaSequence + int64(len(playlist.segments))
				if hasMediaSequence {
					seq = mediaSequence + int64(len(playlist.segments))
				}
				playlist.segments = append(playlist.segments, hlsSegment{uri: resolved.String(), sequence: seq})
				nextIsSegment = false
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "#EXT-X-TARGETDURATION:"):
			if value, err := strconv.ParseFloat(strings.TrimPrefix(line, "#EXT-X-TARGETDURATION:"), 64); err == nil {
				playlist.targetDuration = value
			}
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			if value, err := strconv.ParseInt(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"), 10, 64); err == nil {
				mediaSequence = value
				hasMediaSequence = true
			}
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			if uri := parseAttributeString(line, "URI"); uri != "" {
				resolved, err := finalURL.Parse(uri)
				if err != nil {
					return nil, err
				}
				playlist.mapURI = resolved.String()
			}
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			method := strings.ToUpper(parseAttributeString(line, "METHOD"))
			if method != "" && method != "NONE" {
				return nil, fmt.Errorf("暂不支持加密的 HLS 流: %s", method)
			}
		case strings.HasPrefix(line, "#EXT-X-ENDLIST"):
			playlist.endList = true
		case strings.HasPrefix(line, "#EXTINF:"):
			nextIsSegment = true
		}
	}
	return playlist, nil
}

func fetchPlaylistBody(ctx context.Context, client *http.Client, src Source, playlistURL *url.URL) (string, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, playlistURL.String(), nil)
	if err != nil {
		return "", nil, err
	}
	applyHeaders(req, src)
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("获取 HLS 播放列表失败: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", nil, err
	}
	content := strings.TrimPrefix(string(body), "\ufeff")
	if !strings.HasPrefix(strings.TrimSpace(content), "#EXTM3U") {
		return "", nil, errors.New("响应不是有效的 M3U8 播放列表")
	}
	finalURL := resp.Request.URL
	if finalURL == nil {
		finalURL = playlistURL
	}
	return content, finalURL, nil
}

func fetchSegment(ctx context.Context, client *http.Client, src Source, rawURL, tempDir string) (string, int64, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", 0, err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		file, err := os.CreateTemp(tempDir, ".hls-segment-*.tmp")
		if err != nil {
			return "", 0, err
		}
		tempPath := file.Name()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err == nil {
			applyHeaders(req, src)
			var resp *http.Response
			resp, err = client.Do(req)
			if err == nil {
				if resp.StatusCode != http.StatusOK {
					err = fmt.Errorf("HTTP %d", resp.StatusCode)
				} else {
					var size int64
					size, err = io.Copy(file, resp.Body)
					if closeErr := resp.Body.Close(); err == nil {
						err = closeErr
					}
					if err == nil {
						err = file.Close()
						if err == nil {
							return tempPath, size, nil
						}
					}
				}
				if resp.Body != nil {
					_ = resp.Body.Close()
				}
			}
		}
		_ = file.Close()
		_ = os.Remove(tempPath)
		lastErr = err
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 300 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", 0, ctx.Err()
		case <-timer.C:
		}
	}
	return "", 0, lastErr
}

func fetchBytes(ctx context.Context, client *http.Client, src Source, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	applyHeaders(req, src)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHLSHeaderSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxHLSHeaderSize {
		return nil, fmt.Errorf("HLS 初始化分片超过大小上限 %d", maxHLSHeaderSize)
	}
	return data, nil
}

func applyHeaders(req *http.Request, src Source) {
	req.Header.Set("User-Agent", defaultUserAgent)
	for k, v := range src.Headers {
		req.Header.Set(k, v)
	}
}

func detectHLSExtension(playlist *hlsMediaPlaylist) string {
	candidates := make([]string, 0, len(playlist.segments)+1)
	if playlist.mapURI != "" {
		candidates = append(candidates, playlist.mapURI)
	}
	for _, segment := range playlist.segments {
		candidates = append(candidates, segment.uri)
	}
	for _, raw := range candidates {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		switch strings.ToLower(filepath.Ext(u.Path)) {
		case ".mp4", ".m4s", ".m4v":
			return ".mp4"
		case ".aac":
			return ".aac"
		case ".mp3":
			return ".mp3"
		case ".ts":
			return ".ts"
		}
	}
	return ".ts"
}

func splitLines(body string) []string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return strings.Split(body, "\n")
}

func parseAttributeString(line, key string) string {
	prefix := key + "="
	if index := strings.Index(line, prefix); index >= 0 {
		value := line[index+len(prefix):]
		if strings.HasPrefix(value, `"`) {
			value = value[1:]
			if end := strings.Index(value, `"`); end >= 0 {
				return value[:end]
			}
		}
		if end := strings.Index(value, ","); end >= 0 {
			return value[:end]
		}
		return value
	}
	return ""
}

func parseAttributeInt(line, key string) int {
	value := parseAttributeString(line, key)
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return n
}
