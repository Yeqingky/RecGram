package recorder

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildOutputBaseUsesTemplateAndCustomVariables(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	base, err := buildOutputBase(dir, "抖音", "原主播", "测试房间", now,
		"[{日期-天}][{tag}][{主播名}]", map[string]string{"tag": "自定义/主播"})
	if err != nil {
		t.Fatalf("构建输出文件名失败: %v", err)
	}
	want := filepath.Join(dir, "抖音", "原主播", "[2026-1-2][自定义_主播][原主播]")
	if base != want {
		t.Fatalf("输出路径 = %q, 期望 %q", base, want)
	}
	if err := os.WriteFile(want+".flv", []byte("x"), 0o644); err != nil {
		t.Fatalf("写入同名占位文件失败: %v", err)
	}

	existing, err := buildOutputBase(dir, "抖音", "原主播", "测试房间", now,
		"[{日期-天}][{tag}][{主播名}]", map[string]string{"tag": "自定义/主播"})
	if err != nil {
		t.Fatalf("构建重名输出文件名失败: %v", err)
	}
	if existing != want+"_1" {
		t.Fatalf("重名文件应追加序号: got=%q want=%q", existing, want+"_1")
	}
}

func TestFinalizeRecordingReportsErrorWithoutFiles(t *testing.T) {
	var got RecordingEvent
	r := &runner{
		url: "https://example.com/live",
		onRecord: func(event RecordingEvent) {
			got = event
		},
	}
	r.finalizeRecording(nil, "主播", "房间", errors.New("read tcp: no route to host"))
	if got.Status != "failed" || got.Error != "read tcp: no route to host" || len(got.Files) != 0 {
		t.Fatalf("无分片录制错误事件异常: %+v", got)
	}
}
