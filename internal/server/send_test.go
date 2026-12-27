package server

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
)

func openServerTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func addServerTestAccount(t *testing.T, st *store.Store, authorized bool) store.TelegramAccount {
	t.Helper()
	acc, err := st.AddTelegramAccount(store.TelegramAccount{
		Name:     "测试账号",
		Mode:     "bot",
		APIID:    1,
		APIHash:  "hash",
		BotToken: "token",
	})
	if err != nil {
		t.Fatalf("新增 Telegram 账号失败: %v", err)
	}
	if err := st.UpdateTelegramAccountStatus(acc.ID, authorized, "@tester", 1, false); err != nil {
		t.Fatalf("更新 Telegram 账号状态失败: %v", err)
	}
	updated, err := st.GetTelegramAccount(acc.ID)
	if err != nil {
		t.Fatalf("读取 Telegram 账号失败: %v", err)
	}
	return updated
}

func newServerTestTelegram(t *testing.T, st *store.Store, accounts ...store.TelegramAccount) *telegram.Service {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc := telegram.NewService(ctx, st)
	t.Cleanup(svc.Close)
	for _, account := range accounts {
		if err := svc.Configure(account); err != nil {
			t.Fatalf("配置 Telegram 账号失败: %v", err)
		}
	}
	return svc
}

func insertServerTestRecording(t *testing.T, st *store.Store, path string, accountID int64) int64 {
	t.Helper()
	id, inserted, err := st.InsertRecording(store.Recording{
		TargetURL:         "https://example.com" + path,
		FilePath:          path,
		FileSize:          123,
		Status:            "ready",
		TelegramAccountID: accountID,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入测试录制记录失败: inserted=%v err=%v", inserted, err)
	}
	return id
}

func TestNextSendRecordingSkipsUnauthorizedAccount(t *testing.T) {
	st := openServerTestStore(t)
	unauthorized := addServerTestAccount(t, st, false)
	authorized := addServerTestAccount(t, st, true)
	blockedID := insertServerTestRecording(t, st, "/tmp/blocked.flv", unauthorized.ID)
	sendableID := insertServerTestRecording(t, st, "/tmp/sendable.flv", authorized.ID)
	svc := newServerTestTelegram(t, st, unauthorized, authorized)
	s := &Server{st: st, tg: svc}

	rec, _, found, err := s.nextSendRecording(store.Settings{})
	if err != nil {
		t.Fatalf("选择待发送记录失败: %v", err)
	}
	if !found || rec.ID != sendableID {
		t.Fatalf("应跳过未登录账号并选中已登录账号记录 %d, 实际 found=%v rec=%+v", sendableID, found, rec)
	}
	blocked, err := st.GetRecording(blockedID)
	if err != nil || blocked.Status != "ready" {
		t.Fatalf("未登录账号的记录应保持 ready: %+v err=%v", blocked, err)
	}
}

func TestNextSendRecordingPaginatesPastBlockedAccounts(t *testing.T) {
	st := openServerTestStore(t)
	unauthorized := addServerTestAccount(t, st, false)
	authorized := addServerTestAccount(t, st, true)
	for i := 0; i < sendCandidatePageSize; i++ {
		insertServerTestRecording(t, st, fmt.Sprintf("/tmp/blocked-%d.flv", i), unauthorized.ID)
	}
	orphanID := insertServerTestRecording(t, st, "/tmp/orphan.flv", 9999)
	sendableID := insertServerTestRecording(t, st, "/tmp/sendable.flv", authorized.ID)
	svc := newServerTestTelegram(t, st, unauthorized, authorized)
	s := &Server{st: st, tg: svc}

	rec, _, found, err := s.nextSendRecording(store.Settings{})
	if err != nil {
		t.Fatalf("选择待发送记录失败: %v", err)
	}
	if !found || rec.ID != sendableID {
		t.Fatalf("应跨页跳过阻塞账号并选中记录 %d, 实际 found=%v rec=%+v", sendableID, found, rec)
	}
	orphan, err := st.GetRecording(orphanID)
	if err != nil || orphan.Status != "ready" {
		t.Fatalf("未处理孤儿记录应保持原状态: %+v err=%v", orphan, err)
	}
}
