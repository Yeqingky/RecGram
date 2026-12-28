package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
)

func waitSendTaskRemoved(t *testing.T, s *Server, recID int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.taskMu.Lock()
		_, exists := s.sendTasks[recID]
		s.taskMu.Unlock()
		if !exists {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("等待发送任务结束超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPauseSendTaskRefillsSlotsImmediately(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	settings, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	settings.MaxSendConcurrency = 1
	if err := st.SaveSettings(settings); err != nil {
		t.Fatalf("保存设置失败: %v", err)
	}
	firstID := insertSendConcurrencyRecording(t, st, account.ID, "first", 1)
	insertSendConcurrencyRecording(t, st, account.ID, "second", 1)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.sendLoop()
	}()
	s.triggerSend()

	firstCall := receiveUploadCalls(t, started, 1)[0]
	if firstCall.path != "/tmp/first-a.flv" {
		t.Fatalf("首个上传路径异常: %s", firstCall.path)
	}
	s.taskMu.Lock()
	firstRowID := s.sendTasks[firstID].taskRowID
	s.taskMu.Unlock()
	if err := s.pauseSendTask(firstRowID); err != nil {
		t.Fatalf("暂停发送任务失败: %v", err)
	}
	select {
	case next := <-started:
		if next.path != "/tmp/second-a.flv" {
			t.Fatalf("暂停释放名额后应开始第二个任务, 实际为 %s", next.path)
		}
		next.finish <- nil
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("暂停释放并发名额后未及时调度下一个任务")
	}
	first, err := st.GetRecording(firstID)
	if err != nil || first.Status != "paused" {
		t.Fatalf("暂停后录制状态异常: %+v err=%v", first, err)
	}
}

func TestPauseSendTaskPreservesSuccessReturnedAfterPause(t *testing.T) {
	s, st, account, _ := setupSendConcurrencyTest(t)
	started := make(chan testUploadCall, 4)
	s.sendOutputOverride = func(_ context.Context, _ store.Recording, _ store.Settings, output store.RecordingOutput, onProgress telegram.UploadProgressFunc) error {
		call := testUploadCall{path: output.Path, onProgress: onProgress, finish: make(chan error, 1)}
		started <- call
		return <-call.finish
	}
	recID := insertSendConcurrencyRecording(t, st, account.ID, "paused", 2)
	settings := store.Settings{MaxSendConcurrency: 1}
	if scheduled, err := s.scheduleSendUpload(settings); err != nil || !scheduled {
		t.Fatalf("调度首个文件失败: scheduled=%v err=%v", scheduled, err)
	}
	call := receiveUploadCalls(t, started, 1)[0]
	if call.path != "/tmp/paused-a.flv" {
		t.Fatalf("首个上传路径异常: %s", call.path)
	}
	s.taskMu.Lock()
	taskRowID := s.sendTasks[recID].taskRowID
	s.taskMu.Unlock()
	if err := s.pauseSendTask(taskRowID); err != nil {
		t.Fatalf("暂停发送任务失败: %v", err)
	}
	pausedRec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if pausedRec.Status != "paused" {
		t.Fatalf("暂停后录制状态异常: %+v", pausedRec)
	}
	taskRow, err := st.GetQueueTask(taskRowID)
	if err != nil {
		t.Fatalf("读取发送队列任务失败: %v", err)
	}
	if taskRow.Status != "paused" || taskRow.FinishedAt != 0 {
		t.Fatalf("暂停后队列任务状态异常: %+v", taskRow)
	}
	if err := st.ResumeQueueTask("send", taskRowID, recID); err != nil {
		t.Fatalf("恢复发送任务失败: %v", err)
	}
	if scheduled, err := s.scheduleSendUpload(settings); err != nil || scheduled {
		t.Fatalf("暂停任务在途上传未退出前不应创建重复任务: scheduled=%v err=%v", scheduled, err)
	}
	call.finish <- nil
	waitSendTaskRemoved(t, s, recID)

	rec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if rec.Status != "ready" || len(rec.Outputs) != 2 || !rec.Outputs[0].Sent || rec.Outputs[1].Sent {
		t.Fatalf("暂停后已完成文件状态未保留: status=%s outputs=%+v", rec.Status, rec.Outputs)
	}
	if scheduled, err := s.scheduleSendUpload(settings); err != nil || !scheduled {
		t.Fatalf("恢复后调度剩余文件失败: scheduled=%v err=%v", scheduled, err)
	}
	resumed := receiveUploadCalls(t, started, 1)[0]
	if resumed.path != "/tmp/paused-b.flv" {
		t.Fatalf("恢复后应只上传未完成文件, 实际为 %s", resumed.path)
	}
	resumed.finish <- nil
	deadline := time.Now().Add(2 * time.Second)
	for {
		rec, err = st.GetRecording(recID)
		if err == nil && rec.Status == "sent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("恢复后任务未完成: %+v err=%v", rec, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestShutdownSendTaskRestoresPendingState(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	recID := insertSendConcurrencyRecording(t, st, account.ID, "shutdown", 2)
	settings := store.Settings{MaxSendConcurrency: 2}
	for i := 0; i < 2; i++ {
		if scheduled, err := s.scheduleSendUpload(settings); err != nil || !scheduled {
			t.Fatalf("第 %d 次调度应启动上传: scheduled=%v err=%v", i+1, scheduled, err)
		}
	}
	calls := receiveUploadCalls(t, started, 2)
	s.cancel()
	waitSendTaskRemoved(t, s, recID)
	select {
	case <-calls[0].ctx.Done():
	default:
		t.Fatal("关闭时在途上传上下文应被取消")
	}
	rec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if rec.Status != "pending" {
		t.Fatalf("关闭后在途发送记录应恢复为待发送: %+v", rec)
	}
	rows, err := st.ListUnfinishedQueueTasks("send")
	if err != nil {
		t.Fatalf("读取发送队列失败: %v", err)
	}
	if len(rows) != 1 || rows[0].RecordingID != recID || rows[0].Status != "queued" || rows[0].FinishedAt != 0 {
		t.Fatalf("关闭后发送队列任务应恢复排队: %+v", rows)
	}
}

func TestSendFileFailureKeepsSiblingUploadAndPreservesSuccessOnRetry(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	recID := insertSendConcurrencyRecording(t, st, account.ID, "failure", 2)
	settings := store.Settings{MaxSendConcurrency: 3}
	for i := 0; i < 2; i++ {
		if scheduled, err := s.scheduleSendUpload(settings); err != nil || !scheduled {
			t.Fatalf("第 %d 次调度应启动上传: scheduled=%v err=%v", i+1, scheduled, err)
		}
	}
	calls := receiveUploadCalls(t, started, 2)
	byPath := make(map[string]testUploadCall, len(calls))
	for _, call := range calls {
		byPath[call.path] = call
	}
	byPath["/tmp/failure-a.flv"].finish <- errors.New("upload failed")
	deadline := time.Now().Add(time.Second)
	for {
		s.taskMu.Lock()
		task := s.sendTasks[recID]
		stopping := task != nil && task.stopping
		s.taskMu.Unlock()
		if stopping {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待失败状态设置超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := byPath["/tmp/failure-b.flv"].ctx.Err(); err != nil {
		t.Fatalf("单文件失败不应取消同任务其他正在上传的文件: %v", err)
	}
	byPath["/tmp/failure-b.flv"].finish <- nil
	waitSendTaskRemoved(t, s, recID)

	rec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if rec.Status != "failed" || !strings.Contains(rec.Error, "upload failed") {
		t.Fatalf("失败后录制状态异常: %+v", rec)
	}
	if len(rec.Outputs) != 2 || rec.Outputs[0].Sent || !rec.Outputs[1].Sent {
		t.Fatalf("失败后已完成文件状态未保留: %+v", rec.Outputs)
	}
	var failedRow store.QueueHistory
	rows, err := st.ListFinishedQueueTasks("send", 10)
	if err != nil {
		t.Fatalf("读取发送队列历史失败: %v", err)
	}
	for _, row := range rows {
		if row.RecordingID == recID {
			failedRow = row
			break
		}
	}
	if failedRow.ID == 0 || failedRow.Status != "failed" || failedRow.FinishedAt == 0 {
		t.Fatalf("失败发送队列任务状态异常: %+v", failedRow)
	}
	if _, err := st.RetryRecording(recID, account.ID, 0, "-1001", failedRow.ID); err != nil {
		t.Fatalf("重试录制记录失败: %v", err)
	}
	if scheduled, err := s.scheduleSendUpload(settings); err != nil || !scheduled {
		t.Fatalf("重试后调度失败: scheduled=%v err=%v", scheduled, err)
	}
	retryCall := receiveUploadCalls(t, started, 1)[0]
	if retryCall.path != "/tmp/failure-a.flv" {
		t.Fatalf("重试应只上传失败文件, 实际为 %s", retryCall.path)
	}
	retryCall.finish <- nil
	deadline = time.Now().Add(2 * time.Second)
	for {
		rec, err = st.GetRecording(recID)
		if err == nil && rec.Status == "sent" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("重试后任务未完成: %+v err=%v", rec, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
