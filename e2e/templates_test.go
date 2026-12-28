package e2e

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTemplateSettingsAndTargetCustomVariables(t *testing.T) {
	app := newTestApp(t)
	payload := defaultSettingsPayload()
	payload["filename_template"] = "[{主播名}][{tag}][{日期-天}]"
	payload["description_template"] = "{tag} - {文件名}"
	payload["custom_variables"] = []map[string]string{{"key": "tag", "label": "主播名"}}
	var saved settingsResponse
	app.mustJSON(http.MethodPut, "/api/settings", payload, http.StatusOK, &saved)
	if saved.FilenameTemplate != "[{主播名}][{tag}][{日期-天}]" ||
		saved.DescriptionTemplate != "{tag} - {文件名}" ||
		len(saved.CustomVariables) != 1 ||
		saved.CustomVariables[0].Key != "tag" ||
		saved.CustomVariables[0].Label != "主播名" {
		t.Fatalf("模板设置保存异常: %+v", saved)
	}
	var fetched settingsResponse
	app.mustJSON(http.MethodGet, "/api/settings", nil, http.StatusOK, &fetched)
	if fetched.FilenameTemplate != saved.FilenameTemplate ||
		fetched.DescriptionTemplate != saved.DescriptionTemplate ||
		len(fetched.CustomVariables) != 1 {
		t.Fatalf("模板设置读取异常: %+v", fetched)
	}

	invalid := settingsPayloadWith(map[string]any{
		"custom_variables": []map[string]string{{"key": "BadKey", "label": "名称"}},
	})
	status, data := app.request(http.MethodPut, "/api/settings", invalid)
	if status != http.StatusBadRequest {
		t.Fatalf("非法自定义变量名状态码 = %d, 期望 400, 响应: %s", status, data)
	}

	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer offline.Close()
	targetURL := offline.URL + "/live/template.m3u8"
	var created targetResponse
	app.mustJSON(http.MethodPost, "/api/targets", map[string]string{"url": targetURL}, http.StatusCreated, &created)
	configURL := "/api/targets/" + itoa(created.ID) + "/config"
	configPayload := map[string]any{
		"monitor_interval_seconds":           30,
		"auto_delete_original_after_convert": false,
		"auto_delete_converted_after_send":   false,
		"auto_delete_original_after_send":    false,
		"custom_variables":                   map[string]string{"tag": "主播别名"},
	}
	var updated targetResponse
	app.mustJSON(http.MethodPut, configURL, configPayload, http.StatusOK, &updated)
	if updated.CustomVariables["tag"] != "主播别名" {
		t.Fatalf("目标自定义变量未保存: %+v", updated.CustomVariables)
	}
	configPayload["custom_variables"] = map[string]string{"tag": "更新后的主播名"}
	var updatedAgain targetResponse
	app.mustJSON(http.MethodPut, configURL, configPayload, http.StatusOK, &updatedAgain)
	if updatedAgain.CustomVariables["tag"] != "更新后的主播名" {
		t.Fatalf("目标自定义变量未更新: %+v", updatedAgain.CustomVariables)
	}
	delete(configPayload, "custom_variables")
	var preserved targetResponse
	app.mustJSON(http.MethodPut, configURL, configPayload, http.StatusOK, &preserved)
	if preserved.CustomVariables["tag"] != "更新后的主播名" {
		t.Fatalf("未传自定义变量时应保留原值: %+v", preserved.CustomVariables)
	}
	configPayload["custom_variables"] = map[string]string{"BadKey": "x"}
	status, data = app.request(http.MethodPut, configURL, configPayload)
	if status != http.StatusBadRequest {
		t.Fatalf("目标非法自定义变量名状态码 = %d, 期望 400, 响应: %s", status, data)
	}
}
