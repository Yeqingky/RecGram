package store

import (
	"database/sql"
	"errors"
	"fmt"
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

func TestConvertFailureActionSetting(t *testing.T) {
	st := openTestStore(t)
	settings, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取默认设置失败: %v", err)
	}
	if settings.ConvertFailureAction != ConvertFailureSendOriginal {
		t.Fatalf("默认转码失败处理异常: %q", settings.ConvertFailureAction)
	}
	settings.ConvertFailureAction = ConvertFailureFail
	if err := st.SaveSettings(settings); err != nil {
		t.Fatalf("保存转码失败处理失败: %v", err)
	}
	loaded, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取转码失败处理失败: %v", err)
	}
	if loaded.ConvertFailureAction != ConvertFailureFail {
		t.Fatalf("保存后的转码失败处理异常: %q", loaded.ConvertFailureAction)
	}
	loaded.ConvertFailureAction = "unknown"
	if err := st.SaveSettings(loaded); err != nil {
		t.Fatalf("保存未知转码失败处理失败: %v", err)
	}
	loaded, err = st.GetSettings()
	if err != nil {
		t.Fatalf("读取归一化转码失败处理失败: %v", err)
	}
	if loaded.ConvertFailureAction != ConvertFailureSendOriginal {
		t.Fatalf("未知转码失败处理应回退为发送源文件: %q", loaded.ConvertFailureAction)
	}
}

func TestQueueTaskPauseResumeDeleteAndRetryConvert(t *testing.T) {
	st := openTestStore(t)
	recID, inserted, err := st.InsertRecording(Recording{
		TargetURL: "https://example.com/live",
		FilePath:  "/tmp/queue-action.flv",
		FileSize:  100,
		Status:    "converting",
		CreatedAt: 100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入录制记录失败: inserted=%v err=%v", inserted, err)
	}
	taskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "convert",
		RecordingID: recID,
		Status:      "converting",
		CreatedAt:   110,
	})
	if err != nil {
		t.Fatalf("创建转码任务失败: %v", err)
	}
	if err := st.PauseQueueTask("convert", taskID, recID); err != nil {
		t.Fatalf("暂停转码任务失败: %v", err)
	}
	task, err := st.GetQueueTask(taskID)
	if err != nil || task.Status != "paused" || task.FinishedAt != 0 {
		t.Fatalf("暂停后任务状态异常: %+v err=%v", task, err)
	}
	rec, err := st.GetRecording(recID)
	if err != nil || rec.Status != "paused" {
		t.Fatalf("暂停后录制状态异常: %+v err=%v", rec, err)
	}
	if err := st.ResumeQueueTask("convert", taskID, recID); err != nil {
		t.Fatalf("运行暂停任务失败: %v", err)
	}
	task, err = st.GetQueueTask(taskID)
	if err != nil || task.Status != "queued" || task.FinishedAt != 0 {
		t.Fatalf("运行后任务状态异常: %+v err=%v", task, err)
	}
	rec, err = st.GetRecording(recID)
	if err != nil || rec.Status != "pending" {
		t.Fatalf("运行后录制状态异常: %+v err=%v", rec, err)
	}
	if err := st.ResumeQueueTask("convert", taskID, recID); !errors.Is(err, ErrQueueTaskNotActionable) {
		t.Fatalf("非暂停任务运行应被拒绝, 实际为 %v", err)
	}
	if err := st.UpdateQueueTask(taskID, "failed", "转码失败", 200); err != nil {
		t.Fatalf("标记转码失败失败: %v", err)
	}
	if err := st.DeleteQueueTask(taskID); err != nil {
		t.Fatalf("删除已失败任务失败: %v", err)
	}
	if _, err := st.GetQueueTask(taskID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("删除后任务应不存在, 实际为 %v", err)
	}

	retryRecID, inserted, err := st.InsertRecording(Recording{
		TargetURL: "https://example.com/retry-convert",
		FilePath:  "/tmp/retry-convert.flv",
		FileSize:  100,
		Status:    "failed",
		Error:     "转码失败",
		Outputs:   []RecordingOutput{{Path: "/tmp/retry-convert.mp4", Size: 100}},
		CreatedAt: 100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入待重试录制失败: inserted=%v err=%v", inserted, err)
	}
	retryTaskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "convert",
		RecordingID: retryRecID,
		Status:      "failed",
		Message:     "转码失败",
		CreatedAt:   110,
		FinishedAt:  120,
	})
	if err != nil {
		t.Fatalf("创建失败转码任务失败: %v", err)
	}
	unfinishedSendID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: retryRecID,
		Status:      "queued",
		CreatedAt:   115,
	})
	if err != nil {
		t.Fatalf("创建未结束发送任务失败: %v", err)
	}
	gotRecID, err := st.RetryConvertTask(retryTaskID)
	if err != nil || gotRecID != retryRecID {
		t.Fatalf("重试转码失败: recID=%d err=%v", gotRecID, err)
	}
	task, err = st.GetQueueTask(retryTaskID)
	if err != nil || task.Status != "queued" || task.FinishedAt != 0 || task.Message != "" {
		t.Fatalf("重试后转码任务异常: %+v err=%v", task, err)
	}
	rec, err = st.GetRecording(retryRecID)
	if err != nil || rec.Status != "pending" || rec.Error != "" || len(rec.Outputs) != 0 {
		t.Fatalf("重试后录制状态异常: %+v err=%v", rec, err)
	}
	if _, err := st.GetQueueTask(unfinishedSendID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("重试转码应删除未结束发送任务, 实际为 %v", err)
	}

	pauseRecID, inserted, err := st.InsertRecording(Recording{
		TargetURL: "https://example.com/pause-delete",
		FilePath:  "/tmp/pause-delete.flv",
		Status:    "paused",
		CreatedAt: 100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入暂停录制失败: inserted=%v err=%v", inserted, err)
	}
	pauseTaskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: pauseRecID,
		Status:      "paused",
		CreatedAt:   110,
	})
	if err != nil {
		t.Fatalf("创建暂停发送任务失败: %v", err)
	}
	if err := st.DeleteQueueTask(pauseTaskID); err != nil {
		t.Fatalf("删除暂停任务失败: %v", err)
	}
	pausedRec, err := st.GetRecording(pauseRecID)
	if err != nil || pausedRec.Status != "failed" || pausedRec.Error != "任务已删除" {
		t.Fatalf("删除暂停任务后录制状态异常: %+v err=%v", pausedRec, err)
	}
}

func TestSettingsTemplatesAndCustomVariables(t *testing.T) {
	st := openTestStore(t)
	defaults, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取默认设置失败: %v", err)
	}
	if defaults.FilenameTemplate != "[{四位年}-{月}-{日} {时}-{分}-{秒}][{主播名}][{房间名}]" {
		t.Fatalf("默认文件名模板异常: %q", defaults.FilenameTemplate)
	}
	if defaults.DescriptionTemplate != "{主播名} - {房间名}\n{文件名}" {
		t.Fatalf("默认描述模板异常: %q", defaults.DescriptionTemplate)
	}
	if len(defaults.CustomVariables) != 0 {
		t.Fatalf("默认自定义变量应为空: %+v", defaults.CustomVariables)
	}
	defaults.FilenameTemplate = "[{tag}]-{日期-天}"
	defaults.DescriptionTemplate = "{tag}\n{文件名}"
	defaults.CustomVariables = []CustomVariable{{Key: "tag", Label: "主播名"}}
	if err := st.SaveSettings(defaults); err != nil {
		t.Fatalf("保存模板设置失败: %v", err)
	}
	loaded, err := st.GetSettings()
	if err != nil {
		t.Fatalf("读取模板设置失败: %v", err)
	}
	if loaded.FilenameTemplate != "[{tag}]-{日期-天}" ||
		loaded.DescriptionTemplate != "{tag}\n{文件名}" ||
		len(loaded.CustomVariables) != 1 ||
		loaded.CustomVariables[0] != (CustomVariable{Key: "tag", Label: "主播名"}) {
		t.Fatalf("保存后的模板设置异常: %+v", loaded)
	}
}

func TestTargetCustomVariablesPersistence(t *testing.T) {
	st := openTestStore(t)
	target, err := st.AddTarget("https://example.com/live", true)
	if err != nil {
		t.Fatalf("新增监听目标失败: %v", err)
	}
	if target.CustomVariables == nil || len(target.CustomVariables) != 0 {
		t.Fatalf("新目标自定义变量应为空对象: %+v", target.CustomVariables)
	}
	config := TargetConfig{CustomVariables: map[string]string{"tag": "主播别名"}}
	updated, err := st.SetTargetConfig(target.ID, config)
	if err != nil {
		t.Fatalf("更新目标自定义变量失败: %v", err)
	}
	if updated.CustomVariables["tag"] != "主播别名" {
		t.Fatalf("目标自定义变量未保存: %+v", updated.CustomVariables)
	}
	preserved, err := st.SetTargetConfig(target.ID, TargetConfig{})
	if err != nil {
		t.Fatalf("仅更新其他配置失败: %v", err)
	}
	if preserved.CustomVariables["tag"] != "主播别名" {
		t.Fatalf("未传入自定义变量时应保留原值: %+v", preserved.CustomVariables)
	}
	cleared, err := st.SetTargetConfig(target.ID, TargetConfig{CustomVariables: map[string]string{}})
	if err != nil {
		t.Fatalf("清空目标自定义变量失败: %v", err)
	}
	if len(cleared.CustomVariables) != 0 {
		t.Fatalf("传入空对象应清空自定义变量: %+v", cleared.CustomVariables)
	}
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

func TestDeleteTelegramAccountFailsUnfinishedRecordings(t *testing.T) {
	st := openTestStore(t)
	acc, err := st.AddTelegramAccount(TelegramAccount{
		Name:     "待删除账号",
		Mode:     "bot",
		APIID:    1,
		APIHash:  "hash",
		BotToken: "token",
	})
	if err != nil {
		t.Fatalf("新增 Telegram 账号失败: %v", err)
	}
	statuses := []string{"pending", "converting", "ready", "uploading", "sent"}
	recIDs := make([]int64, len(statuses))
	for i, status := range statuses {
		id, inserted, err := st.InsertRecording(Recording{
			TargetURL:         fmt.Sprintf("https://example.com/live-%d", i),
			FilePath:          fmt.Sprintf("/tmp/delete-%d-%d.flv", acc.ID, i),
			FileSize:          100,
			Status:            status,
			TelegramAccountID: acc.ID,
			TelegramChat:      "-1001",
			CreatedAt:         100,
		})
		if err != nil || !inserted {
			t.Fatalf("插入录制记录失败: status=%s inserted=%v err=%v", status, inserted, err)
		}
		recIDs[i] = id
	}
	unfinishedTaskIDs := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		taskID, err := st.CreateQueueTask(QueueHistory{
			Queue:       "send",
			RecordingID: recIDs[i],
			FileName:    "delete-file.flv",
			Status:      statuses[i],
			CreatedAt:   110,
		})
		if err != nil {
			t.Fatalf("创建未结束队列任务失败: %v", err)
		}
		unfinishedTaskIDs = append(unfinishedTaskIDs, taskID)
	}
	finishedTaskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: recIDs[4],
		FileName:    "sent-file.flv",
		Status:      "sent",
		CreatedAt:   110,
		FinishedAt:  120,
	})
	if err != nil {
		t.Fatalf("创建已结束队列任务失败: %v", err)
	}

	if err := st.DeleteTelegramAccount(acc.ID); err != nil {
		t.Fatalf("删除 Telegram 账号失败: %v", err)
	}
	for i := 0; i < 4; i++ {
		rec, err := st.GetRecording(recIDs[i])
		if err != nil {
			t.Fatalf("读取录制记录失败: %v", err)
		}
		if rec.Status != "failed" || rec.Error != ErrTelegramAccountDeleted.Error() {
			t.Fatalf("状态 %s 的录制记录应标记失败: %+v", statuses[i], rec)
		}
	}
	sent, err := st.GetRecording(recIDs[4])
	if err != nil {
		t.Fatalf("读取已发送录制记录失败: %v", err)
	}
	if sent.Status != "sent" {
		t.Fatalf("已发送记录不应被修改: %+v", sent)
	}
	for _, taskID := range unfinishedTaskIDs {
		task, err := st.GetQueueTask(taskID)
		if err != nil {
			t.Fatalf("读取队列任务失败: %v", err)
		}
		if task.Status != "failed" || task.Message != ErrTelegramAccountDeleted.Error() || task.FinishedAt == 0 {
			t.Fatalf("未结束队列任务应标记失败: %+v", task)
		}
	}
	finishedTask, err := st.GetQueueTask(finishedTaskID)
	if err != nil {
		t.Fatalf("读取已结束队列任务失败: %v", err)
	}
	if finishedTask.Status != "sent" || finishedTask.FinishedAt != 120 {
		t.Fatalf("已结束队列任务不应被修改: %+v", finishedTask)
	}
}

func TestFailOrphanedRecordings(t *testing.T) {
	st := openTestStore(t)
	acc, err := st.AddTelegramAccount(TelegramAccount{
		Name:     "有效账号",
		Mode:     "bot",
		APIID:    1,
		APIHash:  "hash",
		BotToken: "token",
	})
	if err != nil {
		t.Fatalf("新增 Telegram 账号失败: %v", err)
	}
	validID, inserted, err := st.InsertRecording(Recording{
		TargetURL:         "https://example.com/valid",
		FilePath:          "/tmp/orphan-valid.flv",
		Status:            "ready",
		TelegramAccountID: acc.ID,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入有效录制记录失败: inserted=%v err=%v", inserted, err)
	}
	validTaskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: validID,
		Status:      "queued",
		CreatedAt:   110,
	})
	if err != nil {
		t.Fatalf("创建有效队列任务失败: %v", err)
	}
	orphanStatuses := []string{"pending", "converting", "ready", "uploading", "sent"}
	orphanIDs := make([]int64, len(orphanStatuses))
	for i, status := range orphanStatuses {
		id, inserted, err := st.InsertRecording(Recording{
			TargetURL:         fmt.Sprintf("https://example.com/orphan-%d", i),
			FilePath:          fmt.Sprintf("/tmp/orphan-%d.flv", i),
			Status:            status,
			TelegramAccountID: 9999,
			TelegramChat:      "-1001",
			CreatedAt:         100,
		})
		if err != nil || !inserted {
			t.Fatalf("插入孤儿录制记录失败: status=%s inserted=%v err=%v", status, inserted, err)
		}
		orphanIDs[i] = id
	}
	orphanTaskIDs := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		taskID, err := st.CreateQueueTask(QueueHistory{
			Queue:       "send",
			RecordingID: orphanIDs[i],
			Status:      orphanStatuses[i],
			CreatedAt:   110,
		})
		if err != nil {
			t.Fatalf("创建孤儿队列任务失败: %v", err)
		}
		orphanTaskIDs = append(orphanTaskIDs, taskID)
	}
	orphanFinishedTaskID, err := st.CreateQueueTask(QueueHistory{
		Queue:       "send",
		RecordingID: orphanIDs[4],
		Status:      "sent",
		CreatedAt:   110,
		FinishedAt:  120,
	})
	if err != nil {
		t.Fatalf("创建已结束孤儿队列任务失败: %v", err)
	}

	if err := st.FailOrphanedRecordings(999); err != nil {
		t.Fatalf("清理孤儿录制失败: %v", err)
	}
	valid, err := st.GetRecording(validID)
	if err != nil || valid.Status != "ready" {
		t.Fatalf("有效账号录制记录不应被修改: %+v err=%v", valid, err)
	}
	validTask, err := st.GetQueueTask(validTaskID)
	if err != nil || validTask.Status != "queued" || validTask.FinishedAt != 0 {
		t.Fatalf("有效账号队列任务不应被修改: %+v err=%v", validTask, err)
	}
	for i := 0; i < 4; i++ {
		rec, err := st.GetRecording(orphanIDs[i])
		if err != nil {
			t.Fatalf("读取孤儿录制记录失败: %v", err)
		}
		if rec.Status != "failed" || rec.Error != ErrTelegramAccountDeleted.Error() {
			t.Fatalf("孤儿录制记录应标记失败: %+v", rec)
		}
	}
	orphanSent, err := st.GetRecording(orphanIDs[4])
	if err != nil || orphanSent.Status != "sent" {
		t.Fatalf("已发送孤儿记录不应被修改: %+v err=%v", orphanSent, err)
	}
	for _, taskID := range orphanTaskIDs {
		task, err := st.GetQueueTask(taskID)
		if err != nil {
			t.Fatalf("读取孤儿队列任务失败: %v", err)
		}
		if task.Status != "failed" || task.Message != ErrTelegramAccountDeleted.Error() || task.FinishedAt != 999 {
			t.Fatalf("孤儿队列任务应标记失败: %+v", task)
		}
	}
	orphanFinishedTask, err := st.GetQueueTask(orphanFinishedTaskID)
	if err != nil || orphanFinishedTask.Status != "sent" || orphanFinishedTask.FinishedAt != 120 {
		t.Fatalf("已结束孤儿队列任务不应被修改: %+v err=%v", orphanFinishedTask, err)
	}
}

func TestSaveConvertedRejectsDeletedAccount(t *testing.T) {
	st := openTestStore(t)
	readyID, inserted, err := st.InsertRecording(Recording{
		FilePath:          "/tmp/orphan-ready.flv",
		Status:            "converting",
		TelegramAccountID: 9999,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入孤儿录制记录失败: inserted=%v err=%v", inserted, err)
	}
	if err := st.MarkRecordingReady(readyID, []RecordingOutput{{Path: "/tmp/orphan-ready.flv", Original: true}}); !errors.Is(err, ErrTelegramAccountDeleted) {
		t.Fatalf("账号已删除时保存原始分片应返回 ErrTelegramAccountDeleted, 实际为 %v", err)
	}
	rec, err := st.GetRecording(readyID)
	if err != nil || rec.Status != "converting" {
		t.Fatalf("保存失败不应覆盖录制状态: %+v err=%v", rec, err)
	}

	convertedID, inserted, err := st.InsertRecording(Recording{
		FilePath:          "/tmp/orphan-converted.flv",
		Status:            "converting",
		TelegramAccountID: 9999,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入孤儿录制记录失败: inserted=%v err=%v", inserted, err)
	}
	if err := st.SetRecordingConverted(convertedID, []RecordingOutput{{Path: "/tmp/orphan-converted.mp4"}}); !errors.Is(err, ErrTelegramAccountDeleted) {
		t.Fatalf("账号已删除时保存转码结果应返回 ErrTelegramAccountDeleted, 实际为 %v", err)
	}
	rec, err = st.GetRecording(convertedID)
	if err != nil || rec.Status != "converting" {
		t.Fatalf("保存失败不应覆盖录制状态: %+v err=%v", rec, err)
	}

	acc, err := st.AddTelegramAccount(TelegramAccount{
		Name:     "有效账号",
		Mode:     "bot",
		APIID:    1,
		APIHash:  "hash",
		BotToken: "token",
	})
	if err != nil {
		t.Fatalf("新增账号失败: %v", err)
	}
	validID, inserted, err := st.InsertRecording(Recording{
		FilePath:          "/tmp/valid-converting.flv",
		Status:            "converting",
		TelegramAccountID: acc.ID,
		TelegramChat:      "-1001",
		CreatedAt:         100,
	})
	if err != nil || !inserted {
		t.Fatalf("插入有效录制记录失败: inserted=%v err=%v", inserted, err)
	}
	if err := st.SetRecordingConverted(validID, []RecordingOutput{{Path: "/tmp/valid-converting.mp4"}}); err != nil {
		t.Fatalf("账号存在时保存转码结果失败: %v", err)
	}
	rec, err = st.GetRecording(validID)
	if err != nil || rec.Status != "ready" {
		t.Fatalf("保存转码结果后状态应为 ready: %+v err=%v", rec, err)
	}
}
