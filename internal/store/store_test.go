package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertRetryTestRecording(t *testing.T, st *Store, path string) int64 {
	t.Helper()
	id, inserted, err := st.InsertRecording(Recording{
		TargetURL:         "https://example.com/live",
		FileName:          filepath.Base(path),
		FilePath:          path,
		FileSize:          123,
		Status:            "failed",
		TelegramAccountID: 1,
		TelegramTargetID:  2,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入测试录制记录失败: inserted=%v err=%v", inserted, err)
	}
	return id
}

func TestRetryRecordingReusesSelectedSendTask(t *testing.T) {
	st := openTestStore(t)
	recID := insertRetryTestRecording(t, st, "/tmp/retry-a.flv")

	firstID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: recID,
		FileName:    "retry-a.flv",
		Status:      "failed",
		Message:     "发送失败",
		FileSize:    123,
		CreatedAt:   110,
		FinishedAt:  120,
	})
	if err != nil {
		t.Fatalf("创建第一条发送任务失败: %v", err)
	}
	secondID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: recID,
		FileName:    "retry-a.flv",
		Status:      "skipped",
		Message:     "未发送",
		FileSize:    123,
		CreatedAt:   130,
		FinishedAt:  140,
	})
	if err != nil {
		t.Fatalf("创建第二条发送任务失败: %v", err)
	}

	taskRowID, err := st.RetryRecording(recID, 3, 4, "-1002", firstID)
	if err != nil {
		t.Fatalf("重试失败: %v", err)
	}
	if taskRowID != firstID {
		t.Fatalf("应复用点击的发送任务行 %d, 实际为 %d", firstID, taskRowID)
	}
	first, err := st.GetQueueTask(firstID)
	if err != nil {
		t.Fatalf("读取第一条发送任务失败: %v", err)
	}
	if first.Status != "queued" || first.Message != "" || first.FinishedAt != 0 || first.CreatedAt <= 110 {
		t.Fatalf("第一条发送任务未重置为排队中: %+v", first)
	}
	second, err := st.GetQueueTask(secondID)
	if err != nil {
		t.Fatalf("读取第二条发送任务失败: %v", err)
	}
	if second.Status != "skipped" || second.FinishedAt != 140 {
		t.Fatalf("未点击的发送任务不应被修改: %+v", second)
	}
	rec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if rec.Status != "pending" || rec.TelegramAccountID != 3 || rec.TelegramTargetID != 4 || rec.TelegramChat != "-1002" {
		t.Fatalf("录制记录状态或发送目标未更新: %+v", rec)
	}
	if _, err := st.RetryRecording(recID, 3, 4, "-1002", firstID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("重复重试应返回 ErrNoRows, 实际为 %v", err)
	}
}

func TestRetryRecordingFallsBackToLatestSendTask(t *testing.T) {
	st := openTestStore(t)
	recID := insertRetryTestRecording(t, st, "/tmp/retry-b.flv")

	firstID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: recID,
		FileName:    "retry-b.flv",
		Status:      "failed",
		Message:     "失败一",
		CreatedAt:   110,
		FinishedAt:  120,
	})
	if err != nil {
		t.Fatalf("创建第一条发送任务失败: %v", err)
	}
	secondID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: recID,
		FileName:    "retry-b.flv",
		Status:      "failed",
		Message:     "失败二",
		CreatedAt:   130,
		FinishedAt:  140,
	})
	if err != nil {
		t.Fatalf("创建第二条发送任务失败: %v", err)
	}

	taskRowID, err := st.RetryRecording(recID, 1, 2, "-1001", 0)
	if err != nil {
		t.Fatalf("重试失败: %v", err)
	}
	if taskRowID != secondID {
		t.Fatalf("未指定任务行时应复用最近失败行 %d, 实际为 %d", secondID, taskRowID)
	}
	first, _ := st.GetQueueTask(firstID)
	if first.Status != "failed" || first.FinishedAt != 120 {
		t.Fatalf("较早的失败行不应被修改: %+v", first)
	}
	second, _ := st.GetQueueTask(secondID)
	if second.Status != "queued" || second.FinishedAt != 0 {
		t.Fatalf("最近失败行应重置为排队中: %+v", second)
	}
}
