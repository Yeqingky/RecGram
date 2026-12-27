package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeqingky/RecGram/internal/recorder"
	"github.com/Yeqingky/RecGram/internal/store"
)

func TestBuildTaskQueueDynamicOmitsHistoryAndSkipsSync(t *testing.T) {
	st := openServerTestStore(t)
	recID := insertServerTestRecording(t, st, "/tmp/dynamic-ready.flv", 0)
	if err := st.UpdateRecordingStatus(recID, "ready", "", 0); err != nil {
		t.Fatalf("更新录制状态失败: %v", err)
	}
	activeTaskID, err := st.CreateQueueTask(store.QueueHistory{
		Queue:       "send",
		RecordingID: recID,
		FileName:    "dynamic-ready.flv",
		Status:      "uploading",
		CreatedAt:   110,
	})
	if err != nil {
		t.Fatalf("创建进行中发送任务失败: %v", err)
	}
	historyRecID, inserted, err := st.InsertRecording(store.Recording{
		FilePath:  "/tmp/dynamic-history.flv",
		Status:    "failed",
		Error:     "发送失败",
		CreatedAt: 100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入历史录制记录失败: inserted=%v err=%v", inserted, err)
	}
	if _, err := st.CreateQueueTask(store.QueueHistory{
		Queue:       "send",
		RecordingID: historyRecID,
		FileName:    "dynamic-history.flv",
		Status:      "failed",
		Message:     "发送失败",
		CreatedAt:   100,
		FinishedAt:  120,
	}); err != nil {
		t.Fatalf("创建历史发送任务失败: %v", err)
	}
	if _, inserted, err = st.InsertRecording(store.Recording{
		FilePath:  "/tmp/dynamic-pending.flv",
		Status:    "pending",
		CreatedAt: 100,
	}); err != nil || !inserted {
		t.Fatalf("插入待转码录制记录失败: inserted=%v err=%v", inserted, err)
	}

	s := &Server{st: st}
	queue, err := s.buildTaskQueueDynamic()
	if err != nil {
		t.Fatalf("构建动态任务队列失败: %v", err)
	}
	if len(queue.Send.Active) != 1 || queue.Send.Active[0].QueueTaskID != activeTaskID {
		t.Fatalf("动态队列应包含进行中任务: %+v", queue.Send.Active)
	}
	if len(queue.Send.History) != 0 || len(queue.Recording.History) != 0 || len(queue.Convert.History) != 0 {
		t.Fatalf("动态队列不应包含历史任务: %+v", queue)
	}
	convertTasks, err := st.ListUnfinishedQueueTasks("convert")
	if err != nil {
		t.Fatalf("查询转码队列失败: %v", err)
	}
	if len(convertTasks) != 0 {
		t.Fatalf("动态队列构建不应同步创建队列任务: %+v", convertTasks)
	}
}

func TestHandleRecordingEventFailedStatus(t *testing.T) {
	st := openServerTestStore(t)
	url := "https://example.com/failed-live"
	taskID, err := st.CreateQueueTask(store.QueueHistory{
		Queue:     "recording",
		TargetURL: url,
		Status:    "recording",
		CreatedAt: 100,
	})
	if err != nil {
		t.Fatalf("创建录制队列任务失败: %v", err)
	}
	s := &Server{st: st}
	s.handleRecordingEvent(recorder.RecordingEvent{
		URL:         url,
		HostName:    "主播",
		RoomName:    "房间",
		Status:      "failed",
		Error:       "流中断",
		Files:       []recorder.RecordingFile{{Path: "/tmp/failed-live.flv", Size: 100}},
		CompletedAt: time.Unix(200, 0),
	})

	task, err := st.GetQueueTask(taskID)
	if err != nil {
		t.Fatalf("读取录制队列任务失败: %v", err)
	}
	if task.Status != "failed" || task.Message != "流中断" || task.FinishedAt != 200 || task.RecordingID <= 0 {
		t.Fatalf("录制队列任务应记录失败状态: %+v", task)
	}
	rec, err := st.GetRecording(task.RecordingID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if rec.Status != "failed" || rec.Error != "流中断" {
		t.Fatalf("录制记录应记录失败状态: %+v", rec)
	}
	sendHistory, err := st.ListFinishedQueueTasks("send", 10)
	if err != nil {
		t.Fatalf("查询发送历史失败: %v", err)
	}
	if len(sendHistory) != 1 || sendHistory[0].Status != "failed" || sendHistory[0].Message != "流中断" {
		t.Fatalf("发送历史应记录录制失败: %+v", sendHistory)
	}
}

func TestCleanupRecordingTempFiles(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "platform", "host")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("创建测试目录失败: %v", err)
	}
	tempPath := filepath.Join(nested, ".hls-segment-123.tmp")
	keepPath := filepath.Join(nested, "video.flv")
	for _, path := range []string{tempPath, keepPath} {
		if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
			t.Fatalf("写入测试文件失败: %v", err)
		}
	}
	if err := cleanupRecordingTempFiles(dir); err != nil {
		t.Fatalf("清理录制临时文件失败: %v", err)
	}
	if _, err := os.Stat(tempPath); !os.IsNotExist(err) {
		t.Fatalf("HLS 临时文件应被删除: %v", err)
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("正常录制文件不应被删除: %v", err)
	}
	if err := cleanupRecordingTempFiles(filepath.Join(dir, "missing")); err != nil {
		t.Fatalf("目录不存在时应返回 nil: %v", err)
	}
}
