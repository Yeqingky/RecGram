package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Yeqingky/RecGram/internal/store"
)

func defaultSettingsPayload() map[string]any {
	return map[string]any{
		"max_recording_concurrency":          0,
		"max_convert_concurrency":            1,
		"max_send_concurrency":               0,
		"queue_cleanup_days":                 7,
		"premium_4gb_upload":                 true,
		"single_file_size_percent":           90,
		"monitor_interval_seconds":           30,
		"send_target_display_mode":           "name",
		"ffmpeg_path":                        "",
		"convert_failure_action":             "send_original",
		"auto_delete_original_after_convert": false,
		"auto_delete_converted_after_send":   false,
		"auto_delete_original_after_send":    false,
	}
}

func settingsPayloadWith(changes map[string]any) map[string]any {
	payload := defaultSettingsPayload()
	for key, value := range changes {
		payload[key] = value
	}
	return payload
}

func TestHealthAndSettingsFlow(t *testing.T) {
	app := newTestApp(t)

	var health struct {
		Status string `json:"status"`
	}
	app.mustJSON(http.MethodGet, "/api/health", nil, http.StatusOK, &health)
	if health.Status != "ok" {
		t.Fatalf("健康检查返回异常: %+v", health)
	}

	var defaults settingsResponse
	app.mustJSON(http.MethodGet, "/api/settings", nil, http.StatusOK, &defaults)
	if defaults.MaxRecordingConcurrency != 0 ||
		defaults.MaxConvertConcurrency != 1 ||
		defaults.MaxSendConcurrency != 0 ||
		defaults.QueueCleanupDays != 7 ||
		!defaults.Premium4GBUpload ||
		defaults.SingleFileSizePercent != 90 ||
		defaults.MonitorIntervalSeconds != 30 ||
		defaults.SendTargetDisplayMode != "name" ||
		defaults.ConvertFailureAction != "send_original" ||
		defaults.AutoDeleteOriginalAfterConvert ||
		defaults.AutoDeleteConvertedAfterSend ||
		defaults.AutoDeleteOriginalAfterSend {
		t.Fatalf("默认设置异常: %+v", defaults)
	}

	invalidCases := []struct {
		name    string
		changes map[string]any
		wantErr string
	}{
		{"录制并发超限", map[string]any{"max_recording_concurrency": 17}, "最大录制并发"},
		{"转码并发为负", map[string]any{"max_convert_concurrency": -1}, "最大转码并发"},
		{"发送并发超限", map[string]any{"max_send_concurrency": 17}, "最大发送并发"},
		{"清理天数超限", map[string]any{"queue_cleanup_days": 366}, "定期清理天数"},
		{"单文件大小低于下限", map[string]any{"single_file_size_percent": 9}, "单文件大小百分比"},
		{"单文件大小高于上限", map[string]any{"single_file_size_percent": 96}, "单文件大小百分比"},
		{"监听间隔超限", map[string]any{"monitor_interval_seconds": 3601}, "监听间隔"},
		{"转码失败处理无效", map[string]any{"convert_failure_action": "invalid"}, "转码失败处理"},
		{"自动清理冲突", map[string]any{
			"auto_delete_original_after_convert": true,
			"auto_delete_original_after_send":    true,
		}, "不能同时开启"},
		{"FFmpeg 路径无效", map[string]any{"ffmpeg_path": "/nonexistent/recgram-ffmpeg"}, "FFmpeg"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			status, data := app.request(http.MethodPut, "/api/settings", settingsPayloadWith(tc.changes))
			if status != http.StatusBadRequest {
				t.Fatalf("状态码 = %d, 期望 400, 响应: %s", status, data)
			}
			var resp errorResponse
			if err := json.Unmarshal(data, &resp); err != nil {
				t.Fatalf("解析错误响应失败: %v", err)
			}
			if !strings.Contains(resp.Error, tc.wantErr) {
				t.Fatalf("错误信息 = %q, 期望包含 %q", resp.Error, tc.wantErr)
			}
		})
	}

	_, normalized := app.request(http.MethodPut, "/api/settings", settingsPayloadWith(map[string]any{
		"queue_cleanup_days":       0,
		"single_file_size_percent": 0,
		"monitor_interval_seconds": 0,
		"send_target_display_mode": "unknown",
	}))
	var normalizedSettings settingsResponse
	if err := json.Unmarshal(normalized, &normalizedSettings); err != nil {
		t.Fatalf("解析设置响应失败: %v", err)
	}
	if normalizedSettings.QueueCleanupDays != 7 ||
		normalizedSettings.SingleFileSizePercent != 90 ||
		normalizedSettings.MonitorIntervalSeconds != 30 ||
		normalizedSettings.SendTargetDisplayMode != "name" {
		t.Fatalf("默认值归一化异常: %+v", normalizedSettings)
	}

	updatedPayload := settingsPayloadWith(map[string]any{
		"max_recording_concurrency":          2,
		"max_convert_concurrency":            3,
		"max_send_concurrency":               4,
		"queue_cleanup_days":                 14,
		"premium_4gb_upload":                 false,
		"single_file_size_percent":           80,
		"monitor_interval_seconds":           45,
		"send_target_display_mode":           "id",
		"convert_failure_action":             "fail",
		"auto_delete_original_after_convert": true,
		"auto_delete_converted_after_send":   true,
		"auto_delete_original_after_send":    false,
	})
	var updated settingsResponse
	app.mustJSON(http.MethodPut, "/api/settings", updatedPayload, http.StatusOK, &updated)
	if updated.MaxRecordingConcurrency != 2 ||
		updated.MaxConvertConcurrency != 3 ||
		updated.MaxSendConcurrency != 4 ||
		updated.QueueCleanupDays != 14 ||
		updated.Premium4GBUpload ||
		updated.SingleFileSizePercent != 80 ||
		updated.MonitorIntervalSeconds != 45 ||
		updated.SendTargetDisplayMode != "id" ||
		updated.ConvertFailureAction != "fail" ||
		!updated.AutoDeleteOriginalAfterConvert ||
		!updated.AutoDeleteConvertedAfterSend ||
		updated.AutoDeleteOriginalAfterSend {
		t.Fatalf("保存后的设置异常: %+v", updated)
	}

	var fetched settingsResponse
	app.mustJSON(http.MethodGet, "/api/settings", nil, http.StatusOK, &fetched)
	if !reflect.DeepEqual(fetched, updated) {
		t.Fatalf("重新读取设置不一致: got=%+v want=%+v", fetched, updated)
	}

	dataDir := app.dataDir
	app.close()
	restarted := newTestAppAt(t, dataDir)
	var persisted settingsResponse
	restarted.mustJSON(http.MethodGet, "/api/settings", nil, http.StatusOK, &persisted)
	if !reflect.DeepEqual(persisted, updated) {
		t.Fatalf("重启后设置未持久化: got=%+v want=%+v", persisted, updated)
	}
}

func TestTargetLifecycle(t *testing.T) {
	app := newTestApp(t)

	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer offline.Close()
	targetURL := offline.URL + "/live/e2e.m3u8"

	invalidTargets := []struct {
		url     string
		wantErr string
	}{
		{"", "直播间地址不能为空"},
		{"https://example.com", "直播间地址缺少房间号"},
	}
	for _, tc := range invalidTargets {
		status, data := app.request(http.MethodPost, "/api/targets", map[string]string{"url": tc.url})
		if status != http.StatusBadRequest {
			t.Fatalf("无效目标 %q 状态码 = %d, 响应: %s", tc.url, status, data)
		}
		var resp errorResponse
		_ = json.Unmarshal(data, &resp)
		if !strings.Contains(resp.Error, tc.wantErr) {
			t.Fatalf("无效目标错误信息 = %q, 期望包含 %q", resp.Error, tc.wantErr)
		}
	}

	var created targetResponse
	app.mustJSON(http.MethodPost, "/api/targets", map[string]string{"url": targetURL}, http.StatusCreated, &created)
	if created.ID <= 0 || created.URL != targetURL || !created.Enabled || created.Platform != "自定义M3U8" {
		t.Fatalf("创建监听目标响应异常: %+v", created)
	}
	if created.MonitorIntervalSeconds != nil ||
		created.AutoDeleteOriginalAfterConvert != nil ||
		created.AutoDeleteConvertedAfterSend != nil ||
		created.AutoDeleteOriginalAfterSend != nil {
		t.Fatalf("新目标不应保存覆盖项: %+v", created)
	}

	status, data := app.request(http.MethodPost, "/api/targets", map[string]string{"url": targetURL})
	if status != http.StatusConflict {
		t.Fatalf("重复添加状态码 = %d, 响应: %s", status, data)
	}

	var current targetResponse
	eventually(t, 3*time.Second, func() bool {
		var list []targetResponse
		app.mustJSON(http.MethodGet, "/api/targets", nil, http.StatusOK, &list)
		if len(list) != 1 {
			return false
		}
		current = list[0]
		return !current.Initializing
	})
	if current.Listening != true || current.Live || current.Platform != "自定义M3U8" {
		t.Fatalf("目标状态异常: %+v", current)
	}

	var patched targetResponse
	app.mustJSON(http.MethodPatch, "/api/targets/"+itoa(created.ID), map[string]any{"enabled": false}, http.StatusOK, &patched)
	if patched.Enabled || patched.Listening {
		t.Fatalf("停用目标后状态异常: %+v", patched)
	}

	status, data = app.request(http.MethodPatch, "/api/targets/"+itoa(created.ID), map[string]any{
		"telegram_account_id": 12,
		"telegram_target_id":  34,
	})
	if status != http.StatusBadRequest || !strings.Contains(string(data), "Telegram 账号不存在") {
		t.Fatalf("关联不存在账号状态码 = %d, 响应: %s", status, data)
	}
	status, data = app.request(http.MethodPatch, "/api/targets/999999", map[string]any{"enabled": true})
	if status != http.StatusNotFound {
		t.Fatalf("更新不存在目标状态码 = %d, 响应: %s", status, data)
	}

	configURL := "/api/targets/" + itoa(created.ID) + "/config"
	var configured targetResponse
	app.mustJSON(http.MethodPut, configURL, map[string]any{
		"monitor_interval_seconds":           15,
		"auto_delete_original_after_convert": true,
		"auto_delete_converted_after_send":   true,
		"auto_delete_original_after_send":    false,
	}, http.StatusOK, &configured)
	if configured.MonitorIntervalSeconds == nil || *configured.MonitorIntervalSeconds != 15 ||
		configured.AutoDeleteOriginalAfterConvert == nil || !*configured.AutoDeleteOriginalAfterConvert ||
		configured.AutoDeleteConvertedAfterSend == nil || !*configured.AutoDeleteConvertedAfterSend ||
		configured.AutoDeleteOriginalAfterSend != nil {
		t.Fatalf("保存目标配置异常: %+v", configured)
	}

	status, data = app.request(http.MethodPut, configURL, map[string]any{
		"monitor_interval_seconds":           30,
		"auto_delete_original_after_convert": true,
		"auto_delete_converted_after_send":   false,
		"auto_delete_original_after_send":    true,
	})
	if status != http.StatusBadRequest || !strings.Contains(string(data), "不能同时开启") {
		t.Fatalf("冲突清理配置状态码 = %d, 响应: %s", status, data)
	}
	status, data = app.request(http.MethodPut, configURL, map[string]any{
		"monitor_interval_seconds": 0,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("无效监听间隔状态码 = %d, 响应: %s", status, data)
	}

	var cleared targetResponse
	app.mustJSON(http.MethodPut, configURL, map[string]any{
		"monitor_interval_seconds":           30,
		"auto_delete_original_after_convert": false,
		"auto_delete_converted_after_send":   false,
		"auto_delete_original_after_send":    false,
	}, http.StatusOK, &cleared)
	if cleared.MonitorIntervalSeconds != nil ||
		cleared.AutoDeleteOriginalAfterConvert != nil ||
		cleared.AutoDeleteConvertedAfterSend != nil ||
		cleared.AutoDeleteOriginalAfterSend != nil {
		t.Fatalf("与默认值相同的配置不应落库: %+v", cleared)
	}

	app.mustJSON(http.MethodDelete, "/api/targets/"+itoa(created.ID), nil, http.StatusNoContent, nil)
	var list []targetResponse
	app.mustJSON(http.MethodGet, "/api/targets", nil, http.StatusOK, &list)
	if len(list) != 0 {
		t.Fatalf("删除目标后列表应为空: %+v", list)
	}
	app.mustJSON(http.MethodDelete, "/api/targets/"+itoa(created.ID), nil, http.StatusNotFound, nil)
}

type telegramAccountResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	APIID       int    `json:"api_id"`
	Phone       string `json:"phone"`
	HasAPIHash  bool   `json:"has_api_hash"`
	HasBotToken bool   `json:"has_bot_token"`
	Targets     []struct {
		ID     int64  `json:"id"`
		ChatID string `json:"chat_id"`
	} `json:"targets"`
	Status struct {
		Mode       string `json:"mode"`
		Configured bool   `json:"configured"`
		Authorized bool   `json:"authorized"`
		Account    string `json:"account"`
		UserID     int64  `json:"user_id"`
		Premium    bool   `json:"premium"`
		Error      string `json:"error"`
	} `json:"status"`
}

func TestTelegramAPIValidationAndCRUD(t *testing.T) {
	app := newTestApp(t)

	invalidAccounts := []struct {
		payload map[string]any
		wantErr string
	}{
		{map[string]any{"mode": "invalid", "api_id": 1, "api_hash": "hash"}, "账号类型"},
		{map[string]any{"mode": "bot", "api_id": 0, "api_hash": "hash", "bot_token": "token"}, "api_id"},
		{map[string]any{"mode": "bot", "api_id": 1, "api_hash": "", "bot_token": "token"}, "api_hash"},
		{map[string]any{"mode": "bot", "api_id": 1, "api_hash": "hash"}, "bot_token"},
		{map[string]any{"mode": "user", "api_id": 1, "api_hash": "hash"}, "手机号"},
	}
	for _, tc := range invalidAccounts {
		status, data := app.request(http.MethodPost, "/api/telegram/accounts", tc.payload)
		if status != http.StatusBadRequest {
			t.Fatalf("无效账号状态码 = %d, 响应: %s", status, data)
		}
		var resp errorResponse
		_ = json.Unmarshal(data, &resp)
		if !strings.Contains(resp.Error, tc.wantErr) {
			t.Fatalf("无效账号错误信息 = %q, 期望包含 %q", resp.Error, tc.wantErr)
		}
	}

	var created telegramAccountResponse
	app.mustJSON(http.MethodPost, "/api/telegram/accounts", map[string]any{
		"name":      "E2E 机器人",
		"mode":      "bot",
		"api_id":    12345,
		"api_hash":  "e2e-hash",
		"bot_token": "e2e-token",
		"phone":     "",
	}, http.StatusCreated, &created)
	if created.ID <= 0 || created.Name != "E2E 机器人" || created.Mode != "bot" ||
		!created.HasAPIHash || !created.HasBotToken ||
		!created.Status.Configured || created.Status.Authorized || len(created.Targets) != 0 {
		t.Fatalf("创建 Telegram 账号响应异常: %+v", created)
	}

	var accounts []telegramAccountResponse
	app.mustJSON(http.MethodGet, "/api/telegram/accounts", nil, http.StatusOK, &accounts)
	if len(accounts) != 1 || accounts[0].ID != created.ID {
		t.Fatalf("Telegram 账号列表异常: %+v", accounts)
	}

	var updated telegramAccountResponse
	app.mustJSON(http.MethodPut, "/api/telegram/accounts/"+itoa(created.ID), map[string]any{
		"name":      "E2E 改名",
		"mode":      "bot",
		"api_id":    12345,
		"api_hash":  "",
		"bot_token": "",
		"phone":     "",
	}, http.StatusOK, &updated)
	if updated.Name != "E2E 改名" || !updated.HasAPIHash || !updated.HasBotToken || !updated.Status.Configured {
		t.Fatalf("更新 Telegram 账号响应异常: %+v", updated)
	}

	status, data := app.request(http.MethodPost, "/api/telegram/accounts/"+itoa(created.ID)+"/targets", map[string]any{"chat_id": " "})
	if status != http.StatusBadRequest || !strings.Contains(string(data), "不能为空") {
		t.Fatalf("添加空发送目标状态码 = %d, 响应: %s", status, data)
	}
	app.mustJSON(http.MethodDelete, "/api/telegram/targets/999999", nil, http.StatusNotFound, nil)
	app.mustJSON(http.MethodPost, "/api/telegram/targets/999999/test", nil, http.StatusNotFound, nil)
	app.mustJSON(http.MethodPost, "/api/telegram/accounts/999999/refresh", nil, http.StatusNotFound, nil)
	app.mustJSON(http.MethodPost, "/api/telegram/accounts/999999/login/start", nil, http.StatusBadRequest, nil)

	app.mustJSON(http.MethodDelete, "/api/telegram/accounts/"+itoa(created.ID), nil, http.StatusNoContent, nil)
	app.mustJSON(http.MethodGet, "/api/telegram/accounts", nil, http.StatusOK, &accounts)
	if len(accounts) != 0 {
		t.Fatalf("删除账号后列表应为空: %+v", accounts)
	}
	app.mustJSON(http.MethodDelete, "/api/telegram/accounts/"+itoa(created.ID), nil, http.StatusNotFound, nil)
}

func TestTaskQueueRetryAndAssociations(t *testing.T) {
	app := newTestApp(t)
	now := time.Now().Unix()
	filePath := filepath.Join(t.TempDir(), "part.flv")
	if err := os.WriteFile(filePath, []byte("recording-data"), 0o644); err != nil {
		t.Fatalf("创建测试录制文件失败: %v", err)
	}
	fileSize := int64(len("recording-data"))
	recID, inserted, err := app.store.InsertRecording(store.Recording{
		TargetURL:         "https://example.com/live",
		LiveID:            "live-1",
		Platform:          "test",
		HostName:          "E2E 主播",
		RoomName:          "E2E 房间",
		FilePath:          filePath,
		FileName:          "part.flv",
		FileSize:          fileSize,
		Files:             []store.RecordingFile{{Path: filePath, Size: fileSize}},
		Outputs:           []store.RecordingOutput{{Path: filePath, Size: fileSize}},
		Status:            "failed",
		Error:             "发送失败",
		TelegramAccountID: 7,
		TelegramTargetID:  8,
		TelegramChat:      "-1001",
		CreatedAt:         now,
	})
	if err != nil || !inserted {
		t.Fatalf("插入测试录制记录失败: inserted=%v err=%v", inserted, err)
	}
	rootID, err := app.store.CreateQueueTask(store.QueueHistory{
		Queue:       "recording",
		RecordingID: recID,
		FileName:    "part.flv",
		HostName:    "E2E 主播",
		RoomName:    "E2E 房间",
		TargetURL:   "https://example.com/live",
		Status:      "completed",
		FileSize:    fileSize,
		CreatedAt:   now,
		FinishedAt:  now,
	})
	if err != nil {
		t.Fatalf("创建根任务失败: %v", err)
	}
	if err := app.store.SetRecordingTaskID(recID, rootID); err != nil {
		t.Fatalf("设置录制根任务失败: %v", err)
	}
	rootTask, err := app.store.GetQueueTask(rootID)
	if err != nil {
		t.Fatalf("读取根任务失败: %v", err)
	}
	if len(rootTask.TaskCode) != 6 {
		t.Fatalf("根任务编号长度异常: %q", rootTask.TaskCode)
	}
	sendID, err := app.store.CreateQueueTask(store.QueueHistory{
		Queue:       "send",
		TaskID:      rootID,
		RecordingID: recID,
		FileName:    "part.flv",
		HostName:    "E2E 主播",
		RoomName:    "E2E 房间",
		TargetURL:   "https://example.com/live",
		Status:      "failed",
		Message:     "发送失败",
		FileSize:    fileSize,
		CreatedAt:   now + 1,
		FinishedAt:  now + 2,
	})
	if err != nil {
		t.Fatalf("创建发送任务失败: %v", err)
	}
	sendTask, err := app.store.GetQueueTask(sendID)
	if err != nil {
		t.Fatalf("读取发送任务失败: %v", err)
	}
	if sendTask.TaskCode != rootTask.TaskCode {
		t.Fatalf("发送任务编号应继承根任务: got=%q want=%q", sendTask.TaskCode, rootTask.TaskCode)
	}

	var queue taskQueueResponse
	app.mustJSON(http.MethodGet, "/api/task-queue", nil, http.StatusOK, &queue)
	if len(queue.Send.History) != 1 {
		t.Fatalf("发送历史数量 = %d, 期望 1: %+v", len(queue.Send.History), queue.Send)
	}
	historyTask := queue.Send.History[0]
	if historyTask.QueueTaskID != sendID ||
		historyTask.State != "history" ||
		historyTask.Status != "failed" ||
		historyTask.Error != "发送失败" ||
		historyTask.TaskCode != rootTask.TaskCode ||
		!historyTask.Retryable ||
		historyTask.SendProgress != nil {
		t.Fatalf("发送历史任务响应异常: %+v", historyTask)
	}
	if len(queue.Recording.History) != 1 || queue.Recording.History[0].QueueTaskID != rootID {
		t.Fatalf("录制历史任务响应异常: %+v", queue.Recording.History)
	}
	associated := queue.Associations[rootTask.TaskCode]
	if len(associated) != 2 {
		t.Fatalf("关联任务数量 = %d, 期望 2: %+v", len(associated), associated)
	}

	var association struct {
		TaskCode string              `json:"task_code"`
		Tasks    []queueTaskResponse `json:"tasks"`
	}
	app.mustJSON(http.MethodGet, "/api/task-queue/"+rootTask.TaskCode, nil, http.StatusOK, &association)
	if association.TaskCode != rootTask.TaskCode || len(association.Tasks) != 2 {
		t.Fatalf("任务关联查询异常: %+v", association)
	}
	app.mustJSON(http.MethodGet, "/api/task-queue/zzzzzz", nil, http.StatusNotFound, nil)

	app.mustJSON(http.MethodPost, "/api/recordings/"+itoa(recID)+"/retry", map[string]any{"queue_task_id": 999999}, http.StatusBadRequest, nil)
	app.mustJSON(http.MethodPost, "/api/recordings/999999/retry", map[string]any{}, http.StatusNotFound, nil)

	var retryResp struct {
		Status string `json:"status"`
	}
	app.mustJSON(http.MethodPost, "/api/recordings/"+itoa(recID)+"/retry", map[string]any{"queue_task_id": sendID}, http.StatusOK, &retryResp)
	if retryResp.Status != "pending" {
		t.Fatalf("重试响应异常: %+v", retryResp)
	}
	app.mustJSON(http.MethodGet, "/api/task-queue", nil, http.StatusOK, &queue)
	if len(queue.Send.History) != 0 || len(queue.Send.Queued) != 1 {
		t.Fatalf("重试后发送队列状态异常: history=%+v queued=%+v", queue.Send.History, queue.Send.Queued)
	}
	queued := queue.Send.Queued[0]
	if queued.QueueTaskID != sendID || queued.Status != "queued" || queued.State != "queued" || queued.Retryable {
		t.Fatalf("重试复用任务行异常: %+v", queued)
	}
	app.mustJSON(http.MethodPost, "/api/recordings/"+itoa(recID)+"/retry", map[string]any{"queue_task_id": sendID}, http.StatusBadRequest, nil)
}

func TestQueueTaskActions(t *testing.T) {
	app := newTestApp(t)
	now := time.Now().Unix()

	insertTask := func(path, recordStatus, queue, status string, finishedAt int64) (int64, int64, int64) {
		t.Helper()
		recID, inserted, err := app.store.InsertRecording(store.Recording{
			TargetURL: "https://example.com" + path,
			FilePath:  path,
			Status:    recordStatus,
			CreatedAt: now,
		})
		if err != nil || !inserted {
			t.Fatalf("插入测试录制记录失败: inserted=%v err=%v", inserted, err)
		}
		taskID, err := app.store.CreateQueueTask(store.QueueHistory{
			Queue:       queue,
			RecordingID: recID,
			FileName:    filepath.Base(path),
			Status:      status,
			CreatedAt:   now,
			FinishedAt:  finishedAt,
		})
		if err != nil {
			t.Fatalf("创建测试队列任务失败: %v", err)
		}
		return recID, taskID, finishedAt
	}

	resumeRecID, resumeTaskID, _ := insertTask("/tmp/paused-convert.flv", "paused", "convert", "paused", 0)
	var resumeResp struct {
		Status string `json:"status"`
	}
	app.mustJSON(http.MethodPost, "/api/queue-tasks/"+itoa(resumeTaskID)+"/resume", nil, http.StatusOK, &resumeResp)
	if resumeResp.Status != "queued" {
		t.Fatalf("运行暂停任务响应异常: %+v", resumeResp)
	}
	resumedTask, err := app.store.GetQueueTask(resumeTaskID)
	if err != nil || resumedTask.Status != "queued" || resumedTask.FinishedAt != 0 {
		t.Fatalf("运行后任务状态异常: %+v err=%v", resumedTask, err)
	}
	resumedRec, err := app.store.GetRecording(resumeRecID)
	if err != nil || resumedRec.Status != "pending" {
		t.Fatalf("运行后录制状态异常: %+v err=%v", resumedRec, err)
	}
	app.mustJSON(http.MethodPost, "/api/queue-tasks/"+itoa(resumeTaskID)+"/resume", nil, http.StatusBadRequest, nil)

	retryRecID, retryTaskID, _ := insertTask("/tmp/retry-convert.flv", "failed", "convert", "failed", now+10)
	app.mustJSON(http.MethodPost, "/api/queue-tasks/"+itoa(retryTaskID)+"/retry", nil, http.StatusOK, &resumeResp)
	retriedTask, err := app.store.GetQueueTask(retryTaskID)
	if err != nil || retriedTask.Status != "queued" || retriedTask.FinishedAt != 0 {
		t.Fatalf("重试后转码任务异常: %+v err=%v", retriedTask, err)
	}
	retriedRec, err := app.store.GetRecording(retryRecID)
	if err != nil || retriedRec.Status != "pending" {
		t.Fatalf("重试后录制状态异常: %+v err=%v", retriedRec, err)
	}
	app.mustJSON(http.MethodPost, "/api/queue-tasks/"+itoa(retryTaskID)+"/retry", nil, http.StatusBadRequest, nil)

	pauseRecID, pauseTaskID, _ := insertTask("/tmp/delete-paused.flv", "paused", "convert", "paused", 0)
	app.mustJSON(http.MethodDelete, "/api/queue-tasks/"+itoa(pauseTaskID), nil, http.StatusNoContent, nil)
	if _, err := app.store.GetQueueTask(pauseTaskID); err == nil {
		t.Fatal("删除后暂停任务仍存在")
	}
	deletedRec, err := app.store.GetRecording(pauseRecID)
	if err != nil || deletedRec.Status != "failed" || deletedRec.Error != "任务已删除" {
		t.Fatalf("删除暂停任务后录制状态异常: %+v err=%v", deletedRec, err)
	}

	_, sentTaskID, _ := insertTask("/tmp/delete-sent.flv", "sent", "send", "sent", now+20)
	app.mustJSON(http.MethodDelete, "/api/queue-tasks/"+itoa(sentTaskID), nil, http.StatusNoContent, nil)
	if _, err := app.store.GetQueueTask(sentTaskID); err == nil {
		t.Fatal("删除后发送历史任务仍存在")
	}
	_, failedTaskID, _ := insertTask("/tmp/delete-failed.flv", "failed", "convert", "failed", now+30)
	app.mustJSON(http.MethodDelete, "/api/queue-tasks/"+itoa(failedTaskID), nil, http.StatusNoContent, nil)

	_, activeTaskID, _ := insertTask("/tmp/delete-active.flv", "converting", "convert", "converting", 0)
	app.mustJSON(http.MethodDelete, "/api/queue-tasks/"+itoa(activeTaskID), nil, http.StatusBadRequest, nil)
	app.mustJSON(http.MethodPost, "/api/queue-tasks/"+itoa(activeTaskID)+"/pause", nil, http.StatusBadRequest, nil)
	app.mustJSON(http.MethodPost, "/api/queue-tasks/999999/pause", nil, http.StatusNotFound, nil)
	app.mustJSON(http.MethodDelete, "/api/queue-tasks/999999", nil, http.StatusNotFound, nil)
}

func TestTaskQueueAndTargetsSSE(t *testing.T) {
	app := newTestApp(t)

	taskEvents, stopTasks := app.sseEvents("/api/events/task-queue")
	defer stopTasks()
	first := waitSSE(t, taskEvents, 3*time.Second, nil)
	var firstRaw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(first), &firstRaw); err != nil {
		t.Fatalf("解析任务队列 SSE 失败: %v, 数据: %s", err, first)
	}
	if _, ok := firstRaw["history"]; ok {
		t.Fatalf("任务队列 SSE 不应包含历史任务字段: %s", first)
	}
	var firstVersion int64
	if err := json.Unmarshal(firstRaw["meta_version"], &firstVersion); err != nil || firstVersion < 1 {
		t.Fatalf("meta_version 异常: %s", firstRaw["meta_version"])
	}
	for _, key := range []string{"recording", "convert", "send", "associations"} {
		if _, ok := firstRaw[key]; !ok {
			t.Fatalf("任务队列 SSE 缺少字段 %s: %s", key, first)
		}
	}

	_, err := app.store.CreateQueueTask(store.QueueHistory{
		Queue:      "send",
		FileName:   "queued.mp4",
		HostName:   "主播",
		RoomName:   "房间",
		TargetURL:  "https://example.com/live",
		Status:     "uploading",
		FileSize:   2048,
		CreatedAt:  time.Now().Unix(),
		FinishedAt: 0,
	})
	if err != nil {
		t.Fatalf("创建进行中发送任务失败: %v", err)
	}
	next := waitSSE(t, taskEvents, 3*time.Second, func(data string) bool {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &raw); err != nil {
			return false
		}
		var version int64
		if err := json.Unmarshal(raw["meta_version"], &version); err != nil {
			return false
		}
		return version > firstVersion
	})
	if strings.Contains(next, `"file_name"`) {
		t.Fatalf("任务队列 SSE 不应推送静态文件名字段: %s", next)
	}
	var wrapped struct {
		Send queueSectionDynamicResponse `json:"send"`
	}
	if err := json.Unmarshal([]byte(next), &wrapped); err != nil {
		t.Fatalf("解析任务队列 SSE 更新失败: %v, 数据: %s", err, next)
	}
	if len(wrapped.Send.Active) != 1 || wrapped.Send.Active[0].Status != "uploading" || wrapped.Send.Active[0].State != "active" {
		t.Fatalf("任务队列 SSE 进行中任务异常: %s", next)
	}

	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer offline.Close()
	targetURL := offline.URL + "/live/sse.m3u8"
	app.mustJSON(http.MethodPost, "/api/targets", map[string]string{"url": targetURL}, http.StatusCreated, nil)

	targetEvents, stopTargets := app.sseEvents("/api/events/targets")
	defer stopTargets()
	targetData := waitSSE(t, targetEvents, 3*time.Second, func(data string) bool {
		return strings.Contains(data, targetURL)
	})
	var targets []targetResponse
	if err := json.Unmarshal([]byte(targetData), &targets); err != nil {
		t.Fatalf("解析监听目标 SSE 失败: %v, 数据: %s", err, targetData)
	}
	if len(targets) != 1 || targets[0].URL != targetURL || !targets[0].Enabled {
		t.Fatalf("监听目标 SSE 快照异常: %+v", targets)
	}
}

type queueTaskDynamicResponse struct {
	QueueTaskID int64  `json:"queue_task_id"`
	State       string `json:"state"`
	Status      string `json:"status"`
	Error       string `json:"error"`
	FileSize    int64  `json:"file_size"`
	FinishedAt  int64  `json:"finished_at"`
	Retryable   bool   `json:"retryable"`
}

type queueSectionDynamicResponse struct {
	Active []queueTaskDynamicResponse `json:"active"`
	Queued []queueTaskDynamicResponse `json:"queued"`
}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}
