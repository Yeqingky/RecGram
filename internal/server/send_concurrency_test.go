package server

import (
	"context"
	"testing"
	"time"

	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
)

type testUploadCall struct {
	ctx        context.Context
	path       string
	onProgress telegram.UploadProgressFunc
	finish     chan error
}

func insertSendConcurrencyRecording(t *testing.T, st *store.Store, accountID int64, name string, outputs int) int64 {
	t.Helper()
	items := make([]store.RecordingOutput, 0, outputs)
	for i := 0; i < outputs; i++ {
		items = append(items, store.RecordingOutput{
			Path: "/tmp/" + name + "-" + string(rune('a'+i)) + ".flv",
			Size: int64(100 * (i + 1)),
		})
	}
	recID, inserted, err := st.InsertRecording(store.Recording{
		TargetURL:         "https://example.com/" + name,
		FilePath:          items[0].Path,
		FileName:          name + ".flv",
		FileSize:          1000,
		Files:             []store.RecordingFile{{Path: items[0].Path, Size: 1000}},
		Outputs:           items,
		Status:            "ready",
		TelegramAccountID: accountID,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入录制记录失败: inserted=%v err=%v", inserted, err)
	}
	return recID
}

func setupSendConcurrencyTest(t *testing.T) (*Server, *store.Store, store.TelegramAccount, chan testUploadCall) {
	t.Helper()
	st := openServerTestStore(t)
	account := addServerTestAccount(t, st, true)
	svc := newServerTestTelegram(t, st, account)
	s := newQueueActionTestServer(t, st, svc, t.TempDir())
	started := make(chan testUploadCall, 16)
	s.sendOutputOverride = func(ctx context.Context, _ store.Recording, _ store.Settings, output store.RecordingOutput, onProgress telegram.UploadProgressFunc) error {
		call := testUploadCall{ctx: ctx, path: output.Path, onProgress: onProgress, finish: make(chan error, 1)}
		select {
		case started <- call:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-call.finish:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s, st, account, started
}

func receiveUploadCalls(t *testing.T, started <-chan testUploadCall, count int) []testUploadCall {
	t.Helper()
	calls := make([]testUploadCall, 0, count)
	for i := 0; i < count; i++ {
		select {
		case call := <-started:
			calls = append(calls, call)
		case <-time.After(2 * time.Second):
			t.Fatalf("等待上传开始超时, 已收到 %d 个", len(calls))
		}
	}
	return calls
}

func TestSendSchedulerFillsConcurrencyByFile(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	insertSendConcurrencyRecording(t, st, account.ID, "first", 3)
	insertSendConcurrencyRecording(t, st, account.ID, "second", 1)
	settings := store.Settings{MaxSendConcurrency: 3}

	for i := 0; i < 3; i++ {
		scheduled, err := s.scheduleSendUpload(settings)
		if err != nil || !scheduled {
			t.Fatalf("第 %d 次调度应启动文件上传: scheduled=%v err=%v", i+1, scheduled, err)
		}
	}
	scheduled, err := s.scheduleSendUpload(settings)
	if err != nil || scheduled {
		t.Fatalf("并发达到上限后不应继续调度: scheduled=%v err=%v", scheduled, err)
	}
	calls := receiveUploadCalls(t, started, 3)
	paths := map[string]bool{}
	for _, call := range calls {
		paths[call.path] = true
	}
	for _, want := range []string{"/tmp/first-a.flv", "/tmp/first-b.flv", "/tmp/first-c.flv"} {
		if !paths[want] {
			t.Fatalf("单个任务的三个文件应同时上传, 缺少 %s: %+v", want, paths)
		}
	}
	if paths["/tmp/second-a.flv"] {
		t.Fatalf("并发被第一个任务占满时第二个任务应排队: %+v", paths)
	}
	s.taskMu.Lock()
	if len(s.sendTasks) != 1 || s.sendUploadCountLocked() != 3 {
		t.Fatalf("当前活动任务应只有单个任务且 3 个文件上传中: tasks=%d inFlight=%d", len(s.sendTasks), s.sendUploadCountLocked())
	}
	s.taskMu.Unlock()
	for _, call := range calls {
		call.finish <- nil
	}
}

func TestSendSchedulerSharesConcurrencyAcrossTasks(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	firstID := insertSendConcurrencyRecording(t, st, account.ID, "first", 2)
	secondID := insertSendConcurrencyRecording(t, st, account.ID, "second", 2)
	settings := store.Settings{MaxSendConcurrency: 3}

	for i := 0; i < 3; i++ {
		scheduled, err := s.scheduleSendUpload(settings)
		if err != nil || !scheduled {
			t.Fatalf("第 %d 次调度应启动文件上传: scheduled=%v err=%v", i+1, scheduled, err)
		}
	}
	scheduled, err := s.scheduleSendUpload(settings)
	if err != nil || scheduled {
		t.Fatalf("并发达到上限后不应继续调度: scheduled=%v err=%v", scheduled, err)
	}
	calls := receiveUploadCalls(t, started, 3)
	paths := map[string]bool{}
	for _, call := range calls {
		paths[call.path] = true
	}
	for _, want := range []string{"/tmp/first-a.flv", "/tmp/first-b.flv", "/tmp/second-a.flv"} {
		if !paths[want] {
			t.Fatalf("两个任务应按文件共享并发名额, 缺少 %s: %+v", want, paths)
		}
	}
	if paths["/tmp/second-b.flv"] {
		t.Fatalf("第二个任务的第二个文件应等待空闲名额: %+v", paths)
	}
	var firstCall testUploadCall
	for _, call := range calls {
		if call.path == "/tmp/first-a.flv" {
			firstCall = call
		}
	}
	firstCall.finish <- nil
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.taskMu.Lock()
		firstTask := s.sendTasks[firstID]
		firstSent := firstTask != nil && firstTask.outputs[0].Sent
		s.taskMu.Unlock()
		if firstSent {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待首个文件上传完成超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
	scheduled, err = s.scheduleSendUpload(settings)
	if err != nil || !scheduled {
		t.Fatalf("文件完成后应调度第二个任务的剩余文件: scheduled=%v err=%v", scheduled, err)
	}
	next := receiveUploadCalls(t, started, 1)[0]
	if next.path != "/tmp/second-b.flv" {
		t.Fatalf("下一个应上传第二个任务的第二个文件, 实际为 %s", next.path)
	}
	s.taskMu.Lock()
	secondTask := s.sendTasks[secondID]
	if secondTask == nil || !secondTask.inFlight[0] || !secondTask.inFlight[1] {
		t.Fatalf("两个任务应同时处于上传中: %+v", secondTask)
	}
	s.taskMu.Unlock()
	for _, call := range calls {
		if call.path != "/tmp/first-a.flv" {
			call.finish <- nil
		}
	}
	next.finish <- nil
}

func TestSendLoopSchedulesByFileAutomatically(t *testing.T) {
	s, st, account, started := setupSendConcurrencyTest(t)
	firstID := insertSendConcurrencyRecording(t, st, account.ID, "first", 2)
	secondID := insertSendConcurrencyRecording(t, st, account.ID, "second", 2)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.sendLoop()
	}()
	s.triggerSend()

	calls := receiveUploadCalls(t, started, 3)
	byPath := make(map[string]testUploadCall, len(calls))
	for _, call := range calls {
		byPath[call.path] = call
	}
	for _, want := range []string{"/tmp/first-a.flv", "/tmp/first-b.flv", "/tmp/second-a.flv"} {
		if _, ok := byPath[want]; !ok {
			t.Fatalf("应同时开始 %s: %+v", want, byPath)
		}
	}
	s.taskMu.Lock()
	firstRowID := s.sendTasks[firstID].taskRowID
	s.taskMu.Unlock()
	byPath["/tmp/first-a.flv"].onProgress(telegram.UploadProgress{Uploaded: 10, Total: 100, Speed: 5})
	byPath["/tmp/first-b.flv"].onProgress(telegram.UploadProgress{Uploaded: 20, Total: 200, Speed: 7})
	progress, ok := s.getSendProgress(firstRowID)
	if !ok || progress.SentFiles != 0 || progress.TotalFiles != 2 || progress.Uploaded != 30 || progress.Total != 300 || progress.Speed != 12 {
		t.Fatalf("多文件并发上传进度聚合异常: ok=%v progress=%+v", ok, progress)
	}

	byPath["/tmp/first-a.flv"].finish <- nil
	next := receiveUploadCalls(t, started, 1)[0]
	if next.path != "/tmp/second-b.flv" {
		t.Fatalf("文件完成后应自动补位上传 %s, 实际为 %s", "/tmp/second-b.flv", next.path)
	}
	byPath["/tmp/first-b.flv"].finish <- nil
	byPath["/tmp/second-a.flv"].finish <- nil
	next.finish <- nil
	deadline := time.Now().Add(3 * time.Second)
	for {
		first, firstErr := st.GetRecording(firstID)
		second, secondErr := st.GetRecording(secondID)
		s.taskMu.Lock()
		remaining := len(s.sendTasks)
		s.taskMu.Unlock()
		if firstErr == nil && secondErr == nil && first.Status == "sent" && second.Status == "sent" && remaining == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待多文件任务自动完成超时: first=%+v err=%v second=%+v err=%v remaining=%d", first, firstErr, second, secondErr, remaining)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
