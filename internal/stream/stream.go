package stream

import (
	"context"
	"net/url"
	"strings"
)

const defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// Source 表示一路待录制的直播流.
type Source struct {
	URL     *url.URL
	Format  string
	Headers map[string]string
}

// NormalizeFormat 规范化流格式, 无法识别时按 FLV 处理.
func NormalizeFormat(format string, u *url.URL) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "hls", "m3u8", "ts", "fmp4":
		return "hls"
	case "flv":
		return "flv"
	}
	if u != nil {
		path := strings.ToLower(u.Path)
		switch {
		case strings.HasSuffix(path, ".m3u8"), strings.HasSuffix(path, ".ts"):
			return "hls"
		case strings.Contains(path, ".flv"):
			return "flv"
		}
	}
	return "flv"
}

// Record 按流格式录制直播流, basePath 为不带扩展名的输出路径前缀, 返回最终文件路径.
func Record(ctx context.Context, src Source, basePath string) (string, error) {
	return RecordWithStart(ctx, src, basePath, nil)
}

// RecordWithStart 在确定输出文件路径后通过 onStart 通知调用方, 再开始录制.
func RecordWithStart(ctx context.Context, src Source, basePath string, onStart func(path string)) (string, error) {
	if NormalizeFormat(src.Format, src.URL) == "hls" {
		return recordHLS(ctx, src, basePath, onStart)
	}
	output := basePath + ".flv"
	if onStart != nil {
		onStart(output)
	}
	return output, recordFLV(ctx, src, output)
}
