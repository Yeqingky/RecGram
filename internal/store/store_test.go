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

func TestSettingsSingleFileSize(t *testing.T) {
	st := openTestStore(t)
	settings, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取默认设置失败: %v", err)
	}
	if !settings.Premium4GBUpload || settings.SingleFileSizePercent != DefaultSingleFileSizePercent {
		t.Fatalf("默认单文件大小设置错误: %+v", settings)
	}
	if got, want := settings.SingleFileSizeLimitBytes(), int64(1800*1024*1024); got != want {
		t.Fatalf("默认普通账号目标分片上限 = %d, 期望 %d", got, want)
	}
	if got, want := settings.SingleFileSizeLimitForAccountBytes(true), int64(3600*1024*1024); got != want {
		t.Fatalf("Premium 账号目标分片上限 = %d, 期望 %d", got, want)
	}
	if got, want := settings.AccountUploadLimitBytes(true), PremiumFileSizeLimitBytes; got != want {
		t.Fatalf("Premium 账号实际上传上限 = %d, 期望 %d", got, want)
	}
	if got, want := settings.AccountUploadLimitBytes(false), StandardFileSizeLimitBytes; got != want {
		t.Fatalf("普通账号实际上传上限 = %d, 期望 %d", got, want)
	}

	settings.Premium4GBUpload = false
	settings.SingleFileSizePercent = 80
	if err := st.SaveSettings(settings); err != nil {
		t.Fatalf("保存设置失败: %v", err)
	}
	loaded, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if loaded.Premium4GBUpload || loaded.SingleFileSizePercent != 80 {
		t.Fatalf("保存后的单文件大小设置错误: %+v", loaded)
	}
	if got, want := loaded.SingleFileSizeLimitBytes(), int64(1600*1024*1024); got != want {
		t.Fatalf("单文件大小 80%% 的分片上限 = %d, 期望 %d", got, want)
	}
	if got, want := loaded.AccountUploadLimitBytes(true), StandardFileSizeLimitBytes; got != want {
		t.Fatalf("关闭 Premium 4GB 后 Premium 账号上限 = %d, 期望 %d", got, want)
	}
	if got, want := loaded.SingleFileSizeLimitForAccountBytes(true), int64(1600*1024*1024); got != want {
		t.Fatalf("关闭 Premium 4GB 后 Premium 账号目标上限 = %d, 期望 %d", got, want)
	}
	loaded.Premium4GBUpload = true
	if err := st.SaveSettings(loaded); err != nil {
		t.Fatalf("重新开启 Premium 4GB 失败: %v", err)
	}
	loaded, err = st.GetSettings()
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if got, want := loaded.SingleFileSizeLimitBytes(), int64(1600*1024*1024); got != want {
		t.Fatalf("开启 Premium 4GB 后普通账号分片上限 = %d, 期望 %d", got, want)
	}
	if got, want := loaded.SingleFileSizeLimitForAccountBytes(true), int64(3200*1024*1024); got != want {
		t.Fatalf("开启 Premium 4GB 后 Premium 账号目标上限 = %d, 期望 %d", got, want)
	}
	if got := normalizedSingleFileSizePercent(MinSingleFileSizePercent); got != MinSingleFileSizePercent {
		t.Fatalf("最小百分比应允许 %d, 实际为 %d", MinSingleFileSizePercent, got)
	}
	if got := normalizedSingleFileSizePercent(MaxSingleFileSizePercent); got != MaxSingleFileSizePercent {
		t.Fatalf("最大百分比应允许 %d, 实际为 %d", MaxSingleFileSizePercent, got)
	}
	if got := normalizedSingleFileSizePercent(MaxSingleFileSizePercent + 1); got != DefaultSingleFileSizePercent {
		t.Fatalf("超出上限应回退到默认 %d, 实际为 %d", DefaultSingleFileSizePercent, got)
	}
	if got := normalizedSingleFileSizePercent(MinSingleFileSizePercent - 1); got != DefaultSingleFileSizePercent {
		t.Fatalf("低于下限应回退到默认 %d, 实际为 %d", DefaultSingleFileSizePercent, got)
	}
}

func TestTelegramAccountStatusPersistence(t *testing.T) {
	st := openTestStore(t)
	acc, err := st.AddTelegramAccount(TelegramAccount{
		Name:    "测试账号",
		Mode:    "user",
		APIID:   12345,
		APIHash: "hash",
		Phone:   "+8613800000000",
	})
	if err != nil {
		t.Fatalf("新增 Telegram 账号失败: %v", err)
	}
	if acc.Authorized || acc.Account != "" || acc.UserID != 0 || acc.Premium {
		t.Fatalf("新账号状态应为空: %+v", acc)
	}
	if err := st.UpdateTelegramAccountStatus(acc.ID, true, "@tester", 42, true); err != nil {
		t.Fatalf("更新账号状态失败: %v", err)
	}
	got, err := st.GetTelegramAccount(acc.ID)
	if err != nil {
		t.Fatalf("读取账号失败: %v", err)
	}
	if !got.Authorized || got.Account != "@tester" || got.UserID != 42 || !got.Premium {
		t.Fatalf("持久化的账号状态错误: %+v", got)
	}
	updated, err := st.UpdateTelegramAccount(TelegramAccount{
		ID:      acc.ID,
		Name:    "改名",
		Mode:    "user",
		APIID:   12345,
		APIHash: "hash",
		Phone:   "+8613800000000",
	})
	if err != nil {
		t.Fatalf("更新账号失败: %v", err)
	}
	if !updated.Authorized || updated.Account != "@tester" || updated.UserID != 42 || !updated.Premium {
		t.Fatalf("编辑账号不应清空状态: %+v", updated)
	}
	accounts, err := st.ListTelegramAccounts()
	if err != nil || len(accounts) != 1 {
		t.Fatalf("读取账号列表失败: len=%d err=%v", len(accounts), err)
	}
	if !accounts[0].Authorized || accounts[0].Account != "@tester" || accounts[0].UserID != 42 || !accounts[0].Premium {
		t.Fatalf("账号列表状态错误: %+v", accounts[0])
	}
}

func TestTelegramAccountStatusMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("打开旧数据库失败: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE telegram_accounts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL DEFAULT '',
		mode TEXT NOT NULL DEFAULT 'bot',
		api_id INTEGER NOT NULL DEFAULT 0,
		api_hash TEXT NOT NULL DEFAULT '',
		bot_token TEXT NOT NULL DEFAULT '',
		phone TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL
	);
	INSERT INTO telegram_accounts (name, mode, api_id, api_hash, created_at, updated_at)
	VALUES ('旧账号', 'bot', 1, 'hash', 1, 1);`); err != nil {
		_ = db.Close()
		t.Fatalf("创建旧表失败: %v", err)
	}
	_ = db.Close()
	st, err := Open(path)
	if err != nil {
		t.Fatalf("迁移旧数据库失败: %v", err)
	}
	defer st.Close()
	acc, err := st.GetTelegramAccount(1)
	if err != nil {
		t.Fatalf("读取迁移后的账号失败: %v", err)
	}
	if acc.Authorized || acc.Account != "" || acc.UserID != 0 || acc.Premium {
		t.Fatalf("迁移后的状态字段应为空: %+v", acc)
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
