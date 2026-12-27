package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound 表示本机未检测到 ffmpeg.
var ErrNotFound = errors.New("未检测到 ffmpeg, 请安装或设置 FFmpeg 路径")

const checkTimeout = 5 * time.Second

// Resolve 返回可用的 ffmpeg 可执行文件路径.
func Resolve(ctx context.Context, configured string) (string, error) {
	configured = strings.Trim(strings.TrimSpace(configured), "\"'")
	if configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("FFmpeg 路径无效: %w", err)
		}
		if err := verify(ctx, path); err != nil {
			return "", fmt.Errorf("FFmpeg 不可用: %w", err)
		}
		return path, nil
	}
	candidates := make([]string, 0, 4)
	if path, err := exec.LookPath("ffmpeg"); err == nil {
		candidates = append(candidates, path)
	}
	candidates = append(candidates,
		"/usr/bin/ffmpeg",
		"/usr/local/bin/ffmpeg",
		"/opt/homebrew/bin/ffmpeg",
	)
	var lastErr error
	found := false
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		found = true
		if err := verify(ctx, candidate); err == nil {
			return candidate, nil
		} else {
			lastErr = err
		}
	}
	if found && lastErr != nil {
		return "", fmt.Errorf("FFmpeg 不可用: %w", lastErr)
	}
	return "", ErrNotFound
}

func verify(ctx context.Context, path string) error {
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	output, err := exec.CommandContext(checkCtx, path, "-version").CombinedOutput()
	if err != nil {
		if checkCtx.Err() != nil && ctx.Err() == nil {
			return errors.New("检查超时")
		}
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			return err
		}
		return fmt.Errorf("%w: %s", err, firstLine(msg))
	}
	if !strings.HasPrefix(strings.ToLower(string(output)), "ffmpeg version") {
		return errors.New("不是有效的 ffmpeg 可执行文件")
	}
	return nil
}

func firstLine(value string) string {
	if index := strings.IndexByte(value, '\n'); index >= 0 {
		value = value[:index]
	}
	return strings.TrimSpace(value)
}

// Version 返回 ffmpeg 的完整版本号.
func Version(ctx context.Context, path string) (string, error) {
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	output, err := exec.CommandContext(checkCtx, path, "-version").CombinedOutput()
	if err != nil {
		return "", err
	}
	fields := strings.Fields(firstLine(string(output)))
	if len(fields) < 3 || !strings.EqualFold(fields[0], "ffmpeg") || !strings.EqualFold(fields[1], "version") {
		return "", errors.New("不是有效的 ffmpeg 可执行文件")
	}
	return fields[2], nil
}

// VideoInfo 表示视频的基本信息.
type VideoInfo struct {
	Duration      time.Duration
	Width, Height int
}

var (
	durationPattern   = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
	resolutionPattern = regexp.MustCompile(`(?:^|[\s,])(\d{2,5})x(\d{2,5})(?:[\s,\[]|$)`)
)

// ProbeVideo 使用 ffmpeg 读取视频的时长与分辨率.
func ProbeVideo(ctx context.Context, ffmpegPath, inputPath string) (VideoInfo, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, _ := exec.CommandContext(probeCtx, ffmpegPath, "-hide_banner", "-i", inputPath).CombinedOutput()
	var info VideoInfo
	foundVideo := false
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if info.Duration == 0 && strings.Contains(line, "Duration:") {
			if m := durationPattern.FindStringSubmatch(line); m != nil {
				hours, _ := strconv.Atoi(m[1])
				minutes, _ := strconv.Atoi(m[2])
				seconds, _ := strconv.ParseFloat(m[3], 64)
				info.Duration = time.Duration((float64(hours*3600+minutes*60) + seconds) * float64(time.Second))
			}
		}
		if !foundVideo && strings.Contains(line, "Video:") {
			if m := resolutionPattern.FindStringSubmatch(line); m != nil {
				width, _ := strconv.Atoi(m[1])
				height, _ := strconv.Atoi(m[2])
				if width > 0 && height > 0 {
					info.Width = width
					info.Height = height
					foundVideo = true
				}
			}
		}
	}
	if !foundVideo {
		return info, errors.New("未解析到视频分辨率")
	}
	return info, nil
}

// ConvertToMP4 使用 ffmpeg 将录制文件无损封装为 MP4.
func ConvertToMP4(ctx context.Context, ffmpegPath, inputPath, outputPath string) error {
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-hide_banner",
		"-loglevel", "error",
		"-y",
		"-i", inputPath,
		"-map", "0:v?",
		"-map", "0:a?",
		"-c", "copy",
		"-movflags", "+faststart",
		outputPath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			runes := []rune(msg)
			if len(runes) > 500 {
				msg = string(runes[len(runes)-500:])
			}
			return fmt.Errorf("FFmpeg 转换 MP4 失败: %s", msg)
		}
		return fmt.Errorf("FFmpeg 转换 MP4 失败: %w", err)
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		return fmt.Errorf("读取转换结果失败: %w", err)
	}
	if info.IsDir() || info.Size() == 0 {
		return errors.New("FFmpeg 转换 MP4 失败: 输出文件为空")
	}
	return nil
}
