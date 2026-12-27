package server

import (
	"bytes"
	"context"
	"log"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Yeqingky/RecGram/internal/store"
)

func openAuthTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestGenerateAdminPassword(t *testing.T) {
	for i := 0; i < 50; i++ {
		password, err := generateAdminPassword()
		if err != nil {
			t.Fatalf("生成密码失败: %v", err)
		}
		if len(password) < 14 || len(password) > 18 {
			t.Fatalf("密码长度应在 14-18 位, 实际 %d: %q", len(password), password)
		}
		if !strings.ContainsAny(password, passwordUpper) ||
			!strings.ContainsAny(password, passwordLower) ||
			!strings.ContainsAny(password, passwordDigits) {
			t.Fatalf("密码应包含大小写字母和数字: %q", password)
		}
		for _, char := range password {
			if !strings.ContainsRune(passwordAlphabet, char) {
				t.Fatalf("密码包含非法字符 %q: %q", char, password)
			}
		}
	}
}

func TestEnsureAuthPersistsCredentials(t *testing.T) {
	t.Setenv("RECGRAM_ADMIN_PASSWORD", "")
	st := openAuthTestStore(t)
	auth, password, created, err := ensureAuth(st)
	if err != nil {
		t.Fatalf("初始化登录凭据失败: %v", err)
	}
	if !created || auth.username != "admin" || password == "" {
		t.Fatalf("首次初始化凭据异常: auth=%+v password=%q created=%v", auth, password, created)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(auth.passwordHash), []byte(password)); err != nil {
		t.Fatalf("保存的密码哈希不匹配: %v", err)
	}
	reloaded, emptyPassword, reloadedCreated, err := ensureAuth(st)
	if err != nil {
		t.Fatalf("重新读取登录凭据失败: %v", err)
	}
	if reloadedCreated || emptyPassword != "" || reloaded.username != auth.username ||
		reloaded.passwordHash != auth.passwordHash || !bytes.Equal(reloaded.sessionSecret, auth.sessionSecret) {
		t.Fatalf("重启后应复用持久化凭据: %+v", reloaded)
	}
}

func TestSessionTokenLifetime(t *testing.T) {
	secret := []byte("test-session-secret")
	now := time.Unix(1_700_000_000, 0)
	expiresAt := now.Add(authCookieTTL).Unix()
	token := signSessionToken(secret, "admin", expiresAt)
	if username, ok := parseSessionToken(secret, token, now); !ok || username != "admin" {
		t.Fatalf("有效 Cookie 应解析成功: username=%q ok=%v", username, ok)
	}
	if _, ok := parseSessionToken(secret, token, now.Add(authCookieTTL+time.Second)); ok {
		t.Fatal("超过 30 天的 Cookie 不应继续有效")
	}
	if _, ok := parseSessionToken([]byte("other-secret"), token, now); ok {
		t.Fatal("错误密钥不应通过签名校验")
	}
	if _, ok := parseSessionToken(secret, token+"x", now); ok {
		t.Fatal("被篡改的 Cookie 不应通过签名校验")
	}
}

func TestNewLogsInitialCredentialsOnce(t *testing.T) {
	t.Setenv("RECGRAM_ADMIN_PASSWORD", "")
	st := openAuthTestStore(t)
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	srv, err := New(context.Background(), st, t.TempDir(), 30*time.Second)
	log.SetOutput(previous)
	if err != nil {
		t.Fatalf("初始化服务失败: %v", err)
	}
	srv.Close()

	logs := output.String()
	match := regexp.MustCompile(`用户名: admin, 密码: ([A-Za-z0-9]+)`).FindStringSubmatch(logs)
	if len(match) != 2 {
		t.Fatalf("首次启动日志缺少登录凭据: %q", logs)
	}
	if len(match[1]) < 14 || len(match[1]) > 18 {
		t.Fatalf("日志中的随机密码长度异常: %q", match[1])
	}

	output.Reset()
	log.SetOutput(&output)
	restarted, err := New(context.Background(), st, t.TempDir(), 30*time.Second)
	log.SetOutput(previous)
	if err != nil {
		t.Fatalf("再次初始化服务失败: %v", err)
	}
	restarted.Close()
	if strings.Contains(output.String(), "密码:") {
		t.Fatalf("非首次启动不应再次打印登录凭据: %q", output.String())
	}
}
