package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveAndVersionCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("测试脚本依赖 POSIX shell")
	}
	dir := t.TempDir()
	counter := filepath.Join(dir, "calls.log")
	script := filepath.Join(dir, "ffmpeg")
	content := "#!/bin/sh\necho called >> '" + counter + "'\necho 'ffmpeg version 7.1-test Copyright'\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("写入测试 ffmpeg 脚本失败: %v", err)
	}
	InvalidateCache()
	defer InvalidateCache()

	callCount := func() int {
		t.Helper()
		data, err := os.ReadFile(counter)
		if err != nil {
			t.Fatalf("读取调用次数失败: %v", err)
		}
		return len(strings.Split(strings.TrimSpace(string(data)), "\n"))
	}
	ctx := context.Background()
	path, err := Resolve(ctx, script)
	if err != nil {
		t.Fatalf("解析 FFmpeg 路径失败: %v", err)
	}
	if path != script {
		t.Fatalf("解析路径 = %q, 期望 %q", path, script)
	}
	version, err := Version(ctx, path)
	if err != nil {
		t.Fatalf("读取 FFmpeg 版本失败: %v", err)
	}
	if version != "7.1-test" {
		t.Fatalf("版本号 = %q, 期望 7.1-test", version)
	}
	if got := callCount(); got != 1 {
		t.Fatalf("首次解析和读取版本应只启动一次进程, 实际 %d 次", got)
	}
	if _, err := Resolve(ctx, script); err != nil {
		t.Fatalf("再次解析失败: %v", err)
	}
	if _, err := Version(ctx, path); err != nil {
		t.Fatalf("再次读取版本失败: %v", err)
	}
	if got := callCount(); got != 1 {
		t.Fatalf("缓存命中后不应启动进程, 实际 %d 次", got)
	}
	InvalidateCache()
	if _, err := Resolve(ctx, script); err != nil {
		t.Fatalf("失效后解析失败: %v", err)
	}
	if got := callCount(); got != 2 {
		t.Fatalf("缓存失效后应重新启动一次进程, 实际 %d 次", got)
	}
	InvalidateCache()
	if _, err := Version(ctx, path); err != nil {
		t.Fatalf("失效后读取版本失败: %v", err)
	}
	if _, err := Version(ctx, path); err != nil {
		t.Fatalf("再次读取版本失败: %v", err)
	}
	if got := callCount(); got != 3 {
		t.Fatalf("Version 缓存应避免重复启动进程, 实际 %d 次", got)
	}
}
