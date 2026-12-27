package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"
)

func TestAuthCookieFlow(t *testing.T) {
	app := newTestApp(t)
	anonClient := &http.Client{Transport: app.http.Client().Transport}

	status, _, _ := app.requestWithClient(anonClient, http.MethodGet, "/api/settings", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("未登录访问受保护接口状态码 = %d, 期望 401", status)
	}
	status, _, _ = app.requestWithClient(anonClient, http.MethodGet, "/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("健康检查应保持公开访问, 状态码 = %d", status)
	}
	status, _, _ = app.requestWithClient(anonClient, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": "WrongPassword123",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("错误密码登录状态码 = %d, 期望 401", status)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("创建 Cookie Jar 失败: %v", err)
	}
	client := &http.Client{Transport: app.http.Client().Transport, Jar: jar}
	before := time.Now()
	status, headers, data := app.requestWithClient(client, http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": app.password,
	})
	if status != http.StatusOK {
		t.Fatalf("正确密码登录状态码 = %d, 响应: %s", status, data)
	}
	var loginResp struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(data, &loginResp); err != nil || loginResp.Username != "admin" {
		t.Fatalf("登录响应异常: %s err=%v", data, err)
	}
	response := &http.Response{Header: headers}
	var sessionCookie *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == "recgram_session" {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("登录响应未设置会话 Cookie")
	}
	if !sessionCookie.HttpOnly || sessionCookie.Path != "/" {
		t.Fatalf("会话 Cookie 属性异常: %+v", sessionCookie)
	}
	if sessionCookie.MaxAge != 30*24*60*60 {
		t.Fatalf("会话 Cookie Max-Age = %d, 期望 30 天", sessionCookie.MaxAge)
	}
	if sessionCookie.Expires.Before(before.Add(30*24*time.Hour-time.Minute)) ||
		sessionCookie.Expires.After(time.Now().Add(30*24*time.Hour+time.Minute)) {
		t.Fatalf("会话 Cookie 过期时间异常: %v", sessionCookie.Expires)
	}

	status, _, data = app.requestWithClient(client, http.MethodGet, "/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("携带 Cookie 访问受保护接口状态码 = %d, 响应: %s", status, data)
	}
	status, _, data = app.requestWithClient(client, http.MethodGet, "/api/auth/status", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"authenticated":true`) {
		t.Fatalf("已登录状态查询异常: status=%d body=%s", status, data)
	}
	status, _, data = app.requestWithClient(anonClient, http.MethodGet, "/api/auth/status", nil)
	if status != http.StatusOK || !strings.Contains(string(data), `"authenticated":false`) {
		t.Fatalf("未登录状态查询异常: status=%d body=%s", status, data)
	}
}
