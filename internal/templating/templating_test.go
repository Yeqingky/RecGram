package templating

import (
	"testing"
	"time"
)

func TestRenderAndVariables(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	values := FilenameVariables(now, "抖音", "夜轻酱", "测试房间", map[string]string{"tag": "自定义主播"})
	if got, want := Render(DefaultFilenameTemplate, values), "[2026-01-02 03-04-05][夜轻酱][测试房间]"; got != want {
		t.Fatalf("默认文件名渲染 = %q, 期望 %q", got, want)
	}
	if got, want := Render("{日期-天}|{日期-秒}|{tag}", values), "2026-1-2|2026-1-2 03:04:05|自定义主播"; got != want {
		t.Fatalf("模板渲染 = %q, 期望 %q", got, want)
	}
	descValues := DescriptionVariables(now, "抖音", "夜轻酱", "测试房间", "video.mp4", map[string]string{"tag": "自定义主播"})
	if got, want := Render(DefaultDescriptionTemplate, descValues), "夜轻酱 - 测试房间\nvideo.mp4"; got != want {
		t.Fatalf("默认描述渲染 = %q, 期望 %q", got, want)
	}
	if got := Render("{unknown}-{tag}", descValues); got != "{unknown}-自定义主播" {
		t.Fatalf("未知变量应保持原样: %q", got)
	}
}

func TestValidCustomVariableKey(t *testing.T) {
	for _, key := range []string{"tag", "hostname", "a"} {
		if !ValidCustomVariableKey(key) {
			t.Fatalf("合法变量名被拒绝: %q", key)
		}
	}
	for _, key := range []string{"", "Tag", "tag1", "tag_1", "主播"} {
		if ValidCustomVariableKey(key) {
			t.Fatalf("非法变量名被接受: %q", key)
		}
	}
}
