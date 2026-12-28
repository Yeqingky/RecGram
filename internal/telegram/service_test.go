package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/gotd/td/telegram"

	"github.com/Yeqingky/RecGram/internal/store"
)

func TestWorkerRunsCommandsConcurrently(t *testing.T) {
	w := &worker{
		ctx:  context.Background(),
		cmds: make(chan command, 16),
	}
	serveCtx, cancelServe := context.WithCancel(context.Background())
	defer cancelServe()
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- w.serveCommands(serveCtx, nil)
	}()

	started := make(chan int, 3)
	release := make(chan struct{})
	results := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func(index int) {
			_, err := w.do(serveCtx, func(context.Context, *telegram.Client, *worker) (any, error) {
				started <- index
				<-release
				return nil, nil
			})
			results <- err
		}(i)
	}
	timeout := time.After(2 * time.Second)
	for i := 0; i < 3; i++ {
		select {
		case <-started:
		case <-timeout:
			t.Fatal("命令未同时开始执行")
		}
	}
	close(release)
	for i := 0; i < 3; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("并发命令执行失败: %v", err)
			}
		case <-timeout:
			t.Fatal("等待并发命令完成超时")
		}
	}
	cancelServe()
	select {
	case <-serveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("等待命令服务退出超时")
	}
}

func TestWorkerSlowCommandDoesNotBlockDispatch(t *testing.T) {
	w := &worker{
		ctx:  context.Background(),
		cmds: make(chan command, 16),
	}
	serveCtx, cancelServe := context.WithCancel(context.Background())
	defer cancelServe()
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- w.serveCommands(serveCtx, nil)
	}()

	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	slowDone := make(chan error, 1)
	go func() {
		_, err := w.do(serveCtx, func(context.Context, *telegram.Client, *worker) (any, error) {
			close(slowStarted)
			<-releaseSlow
			return nil, nil
		})
		slowDone <- err
	}()
	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("慢命令未开始执行")
	}

	fastDone := make(chan error, 1)
	go func() {
		_, err := w.do(serveCtx, func(context.Context, *telegram.Client, *worker) (any, error) {
			return "ok", nil
		})
		fastDone <- err
	}()
	select {
	case err := <-fastDone:
		if err != nil {
			t.Fatalf("快命令执行失败: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("慢命令阻塞了后续命令分发")
	}
	close(releaseSlow)
	select {
	case err := <-slowDone:
		if err != nil {
			t.Fatalf("慢命令执行失败: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待慢命令完成超时")
	}
	cancelServe()
	select {
	case <-serveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("等待命令服务退出超时")
	}
}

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
