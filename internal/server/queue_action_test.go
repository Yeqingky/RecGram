package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
)

func newQueueActionTestServer(t *testing.T, st *store.Store, svc *telegram.Service, dataDir string) *Server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		ctx:            ctx,
		cancel:         cancel,
		st:             st,
		dataDir:        dataDir,
		tg:             svc,
		convertWake:    make(chan struct{}, 1),
		sendWake:       make(chan struct{}, 1),
		targetWake:     make(chan struct{}, 1),
		queueWake:      make(chan struct{}, 1),
		targetBroker:   newSSEBroker(),
		queueBroker:    newSSEBroker(),
		convertTasks:   make(map[int64]*activeTask),
		sendTasks:      make(map[int64]*activeTask),
		sendProgress:   make(map[int64]queueSendProgressDTO),
		convertBlocked: make(map[int64]time.Time),
	}
	t.Cleanup(func() {
		cancel()
		s.wg.Wait()
	})
	return s
}

func writeFFmpegScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("测试脚本依赖 POSIX shell")
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatalf("写入测试 ffmpeg 脚本失败: %v", err)
	}
	return path
}

func TestRunConvertTaskFailureActions(t *testing.T) {
	cases := []struct {
		name               string
		action             string
		wantRecordStatus   string
		wantMessageContain string
		wantSendTask       bool
	}{
		{
			name:               "标记失败",
			action:             store.ConvertFailureFail,
			wantRecordStatus:   "failed",
			wantMessageContain: "转为 MP4 失败",
			wantSendTask:       false,
		},
		{
			name:               "发送源文件",
			action:             store.ConvertFailureSendOriginal,
			wantRecordStatus:   "ready",
			wantMessageContain: "已发送原始分片",
			wantSendTask:       true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			st := openServerTestStore(t)
			account := addServerTestAccount(t, st, true)
			svc := newServerTestTelegram(t, st, account)
			ffmpegPath := writeFFmpegScript(t, dir, "ffmpeg-fail",
				"#!/bin/sh\nif [ \"$1\" = \"-version\" ]; then echo 'ffmpeg version 7.1-test Copyright'; exit 0; fi\necho 'bad input' >&2\nexit 1\n")
			inputPath := filepath.Join(dir, "input.flv")
			if err := os.WriteFile(inputPath, []byte("recording-data"), 0o644); err != nil {
				t.Fatalf("写入测试录制文件失败: %v", err)
			}
			recID, inserted, err := st.InsertRecording(store.Recording{
				TargetURL:         "https://example.com/live",
				FilePath:          inputPath,
				FileName:          "input.flv",
				FileSize:          14,
				Files:             []store.RecordingFile{{Path: inputPath, Size: 14}},
				Status:            "converting",
				TelegramAccountID: account.ID,
				TelegramChat:      "-1001",
				CreatedAt:         100,
			})
			if err != nil || !inserted {
				t.Fatalf("插入录制记录失败: inserted=%v err=%v", inserted, err)
			}
			taskID, err := st.CreateQueueTask(store.QueueHistory{
				Queue:       "convert",
				RecordingID: recID,
				FileName:    "input.flv",
				Status:      "converting",
				CreatedAt:   110,
			})
			if err != nil {
				t.Fatalf("创建转码任务失败: %v", err)
			}
			rec, err := st.GetRecording(recID)
			if err != nil {
				t.Fatalf("读取录制记录失败: %v", err)
			}
			s := newQueueActionTestServer(t, st, svc, dir)
			taskCtx, cancel := context.WithCancel(s.ctx)
			task := s.addConvertTask(rec, taskID, cancel)
			s.wg.Add(1)
			s.runConvertTask(taskCtx, rec, taskID, store.Settings{
				FFmpegPath:           ffmpegPath,
				ConvertFailureAction: tc.action,
			}, task)

			taskRow, err := st.GetQueueTask(taskID)
			if err != nil {
				t.Fatalf("读取转码任务失败: %v", err)
			}
			if taskRow.Status != "failed" || taskRow.FinishedAt == 0 || !strings.Contains(taskRow.Message, tc.wantMessageContain) {
				t.Fatalf("转码任务状态异常: %+v", taskRow)
			}
			recRow, err := st.GetRecording(recID)
			if err != nil {
				t.Fatalf("读取录制记录失败: %v", err)
			}
			if recRow.Status != tc.wantRecordStatus {
				t.Fatalf("录制状态 = %q, 期望 %q", recRow.Status, tc.wantRecordStatus)
			}
			unfinishedSend, err := st.ListUnfinishedQueueTasks("send")
			if err != nil {
				t.Fatalf("读取发送队列失败: %v", err)
			}
			finishedSend, err := st.ListFinishedQueueTasks("send", 10)
			if err != nil {
				t.Fatalf("读取发送历史失败: %v", err)
			}
			if tc.wantSendTask {
				if len(unfinishedSend) != 1 || unfinishedSend[0].Status != "queued" {
					t.Fatalf("应创建排队中的发送任务: %+v", unfinishedSend)
				}
			} else if len(unfinishedSend) != 0 || len(finishedSend) != 0 {
				t.Fatalf("转码失败时不应创建发送任务: unfinished=%+v finished=%+v", unfinishedSend, finishedSend)
			}
		})
	}
}

func TestPauseConvertTaskCancelsAndPreservesPausedState(t *testing.T) {
	dir := t.TempDir()
	st := openServerTestStore(t)
	account := addServerTestAccount(t, st, true)
	svc := newServerTestTelegram(t, st, account)
	markerPath := filepath.Join(dir, "started")
	script := writeFFmpegScript(t, dir, "ffmpeg-sleep", fmt.Sprintf(
		"#!/bin/sh\nif [ \"$1\" = \"-version\" ]; then echo 'ffmpeg version 7.1-test Copyright'; exit 0; fi\ntouch '%s'\nexec sleep 30\n",
		markerPath,
	))
	inputPath := filepath.Join(dir, "input.flv")
	if err := os.WriteFile(inputPath, []byte("recording-data"), 0o644); err != nil {
		t.Fatalf("写入测试录制文件失败: %v", err)
	}
	recID, inserted, err := st.InsertRecording(store.Recording{
		TargetURL:         "https://example.com/live",
		FilePath:          inputPath,
		FileName:          "input.flv",
		FileSize:          14,
		Files:             []store.RecordingFile{{Path: inputPath, Size: 14}},
		Status:            "converting",
		TelegramAccountID: account.ID,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入录制记录失败: inserted=%v err=%v", inserted, err)
	}
	taskID, err := st.CreateQueueTask(store.QueueHistory{
		Queue:       "convert",
		RecordingID: recID,
		FileName:    "input.flv",
		Status:      "converting",
		CreatedAt:   110,
	})
	if err != nil {
		t.Fatalf("创建转码任务失败: %v", err)
	}
	rec, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	s := newQueueActionTestServer(t, st, svc, dir)
	taskCtx, cancel := context.WithCancel(s.ctx)
	task := s.addConvertTask(rec, taskID, cancel)
	done := make(chan struct{})
	s.wg.Add(1)
	go func() {
		defer close(done)
		s.runConvertTask(taskCtx, rec, taskID, store.Settings{FFmpegPath: script}, task)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(markerPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待测试 ffmpeg 启动超时")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.pauseConvertTask(taskID); err != nil {
		t.Fatalf("暂停转码任务失败: %v", err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("暂停后转码任务未及时退出")
	}
	taskRow, err := st.GetQueueTask(taskID)
	if err != nil {
		t.Fatalf("读取转码任务失败: %v", err)
	}
	if taskRow.Status != "paused" || taskRow.FinishedAt != 0 {
		t.Fatalf("暂停后任务状态异常: %+v", taskRow)
	}
	recRow, err := st.GetRecording(recID)
	if err != nil {
		t.Fatalf("读取录制记录失败: %v", err)
	}
	if recRow.Status != "paused" {
		t.Fatalf("暂停后录制状态 = %q, 期望 paused", recRow.Status)
	}
}
