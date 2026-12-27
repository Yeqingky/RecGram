package telegram

import (
	"testing"

	"github.com/Yeqingky/RecGram/internal/store"
)

func TestStatusFromAccount(t *testing.T) {
	status := StatusFromAccount(store.TelegramAccount{
		Mode:       "user",
		APIID:      1,
		APIHash:    "hash",
		Phone:      "+8613800000000",
		Authorized: true,
		Account:    "@tester",
		UserID:     42,
		Premium:    true,
	})
	if !status.Configured || !status.Authorized || status.Account != "@tester" || status.UserID != 42 || !status.Premium {
		t.Fatalf("持久化状态转换错误: %+v", status)
	}
	unconfigured := StatusFromAccount(store.TelegramAccount{
		Mode:       "bot",
		APIID:      1,
		APIHash:    "hash",
		Authorized: true,
		Account:    "@stale",
	})
	if unconfigured.Configured || unconfigured.Authorized || unconfigured.Account != "" || unconfigured.Error == "" {
		t.Fatalf("未配置账号不应返回登录状态: %+v", unconfigured)
	}
}

func TestFileSizeLimit(t *testing.T) {
	cases := []struct {
		premium     bool
		premium4GB  bool
		expectedMiB int64
	}{
		{false, false, 2000},
		{false, true, 2000},
		{true, false, 2000},
		{true, true, 4000},
	}
	for _, tc := range cases {
		got := fileSizeLimit(tc.premium, tc.premium4GB)
		want := tc.expectedMiB * 1024 * 1024
		if got != want {
			t.Fatalf("fileSizeLimit(%v, %v) = %d, want %d MiB", tc.premium, tc.premium4GB, got, tc.expectedMiB)
		}
	}
}
