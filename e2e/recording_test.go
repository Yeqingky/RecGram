package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecordingProducesSkippedSendTask(t *testing.T) {
	const playlist = "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:1\n" +
		"#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"
	const segment = "FAKE-HLS-SEGMENT-DATA"

	var playlistRequests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/live/e2e.m3u8", func(w http.ResponseWriter, r *http.Request) {
		// 第一次是开播探测, 第二次是录制时读取媒体列表, 之后返回 404 模拟下播.
		if playlistRequests.Add(1) > 2 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = io.WriteString(w, playlist)
	})
	mux.HandleFunc("/live/seg1.ts", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, segment)
	})
	streamServer := httptest.NewServer(mux)
	defer streamServer.Close()

	app := newTestApp(t)
	targetURL := streamServer.URL + "/live/e2e.m3u8"
	var target targetResponse
	app.mustJSON(http.MethodPost, "/api/targets", map[string]string{"url": targetURL}, http.StatusCreated, &target)

	var queue taskQueueResponse
	eventually(t, 5*time.Second, func() bool {
		app.mustJSON(http.MethodGet, "/api/task-queue", nil, http.StatusOK, &queue)
		return len(queue.Send.History) > 0
	})
	if len(queue.Send.History) != 1 {
		t.Fatalf("发送历史数量 = %d, 期望 1: %+v", len(queue.Send.History), queue.Send.History)
	}
	skipped := queue.Send.History[0]
	if skipped.Status != "skipped" ||
		skipped.Error != "未配置 Telegram 发送目标" ||
		skipped.FileName == "" ||
		!strings.HasSuffix(skipped.FileName, ".ts") ||
		skipped.FileSize != int64(len(segment)) {
		t.Fatalf("跳过发送任务异常: %+v", skipped)
	}
	if !skipped.Retryable {
		t.Fatalf("未配置发送目标的跳过任务应可重试: %+v", skipped)
	}
	if len(queue.Recording.History) != 1 {
		t.Fatalf("录制历史数量 = %d, 期望 1: %+v", len(queue.Recording.History), queue.Recording.History)
	}
	rootTask := queue.Recording.History[0]
	if rootTask.Status != "completed" || rootTask.TaskCode == "" || skipped.TaskCode != rootTask.TaskCode {
		t.Fatalf("录制任务或任务编号异常: root=%+v send=%+v", rootTask, skipped)
	}
	if associated := queue.Associations[rootTask.TaskCode]; len(associated) != 2 {
		t.Fatalf("录制任务关联数量 = %d, 期望 2: %+v", len(associated), associated)
	}

	var recordingFile string
	err := filepath.WalkDir(filepath.Join(app.dataDir, "recordings"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".ts") {
			recordingFile = path
		}
		return nil
	})
	if err != nil {
		t.Fatalf("查找录制文件失败: %v", err)
	}
	if recordingFile == "" {
		t.Fatal("未找到录制输出文件")
	}
	data, err := os.ReadFile(recordingFile)
	if err != nil {
		t.Fatalf("读取录制文件失败: %v", err)
	}
	if string(data) != segment {
		t.Fatalf("录制文件内容 = %q, 期望 %q", string(data), segment)
	}
}
