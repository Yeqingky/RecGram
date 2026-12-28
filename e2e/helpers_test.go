package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Yeqingky/RecGram/internal/server"
	"github.com/Yeqingky/RecGram/internal/store"
)

const e2eAdminPassword = "RecGramE2e123456"

func TestMain(m *testing.M) {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	os.Exit(m.Run())
}

type testApp struct {
	t        *testing.T
	dataDir  string
	store    *store.Store
	server   *server.Server
	http     *httptest.Server
	client   *http.Client
	password string
	once     sync.Once
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	return newTestAppAt(t, t.TempDir())
}

func newTestAppAt(t *testing.T, dataDir string) *testApp {
	t.Helper()
	t.Setenv("RECGRAM_ADMIN_PASSWORD", e2eAdminPassword)
	st, err := store.Open(filepath.Join(dataDir, "recgram.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	srv, err := server.New(context.Background(), st, dataDir, 30*time.Second)
	if err != nil {
		_ = st.Close()
		t.Fatalf("初始化测试服务失败: %v", err)
	}
	hs := httptest.NewServer(srv.Handler())
	jar, err := cookiejar.New(nil)
	if err != nil {
		hs.Close()
		srv.Close()
		_ = st.Close()
		t.Fatalf("创建 Cookie Jar 失败: %v", err)
	}
	app := &testApp{
		t:        t,
		dataDir:  dataDir,
		store:    st,
		server:   srv,
		http:     hs,
		client:   &http.Client{Transport: hs.Client().Transport, Jar: jar},
		password: e2eAdminPassword,
	}
	t.Cleanup(app.close)
	app.login()
	return app
}

func (a *testApp) login() {
	a.t.Helper()
	status, data := a.request(http.MethodPost, "/api/auth/login", map[string]string{
		"username": "admin",
		"password": a.password,
	})
	if status != http.StatusOK {
		a.t.Fatalf("测试登录失败: status=%d body=%s", status, data)
	}
}

func (a *testApp) close() {
	a.once.Do(func() {
		a.http.Close()
		a.server.Close()
		if err := a.store.Close(); err != nil {
			a.t.Logf("关闭测试数据库失败: %v", err)
		}
	})
}

func (a *testApp) request(method, path string, body any) (int, []byte) {
	a.t.Helper()
	status, _, data := a.requestWithClient(a.client, method, path, body)
	return status, data
}

func (a *testApp) requestWithClient(client *http.Client, method, path string, body any) (int, http.Header, []byte) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			a.t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.http.URL+path, reader)
	if err != nil {
		a.t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s 请求失败: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatalf("读取响应失败: %v", err)
	}
	return resp.StatusCode, resp.Header, data
}

func (a *testApp) mustJSON(method, path string, body any, wantStatus int, out any) []byte {
	a.t.Helper()
	status, data := a.request(method, path, body)
	if status != wantStatus {
		a.t.Fatalf("%s %s 状态码 = %d, 期望 %d, 响应: %s", method, path, status, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			a.t.Fatalf("解析 %s %s 响应失败: %v, 响应: %s", method, path, err, data)
		}
	}
	return data
}

func (a *testApp) sseEvents(path string) (<-chan string, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan string, 16)
	go func() {
		defer close(events)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.http.URL+path, nil)
		if err != nil {
			return
		}
		resp, err := a.client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			select {
			case events <- strings.TrimPrefix(line, "data: "):
			case <-ctx.Done():
				return
			}
		}
	}()
	return events, cancel
}

func waitSSE(t *testing.T, events <-chan string, timeout time.Duration, match func(string) bool) string {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case data, ok := <-events:
			if !ok {
				t.Fatal("SSE 连接已关闭")
			}
			if match == nil || match(data) {
				return data
			}
		case <-timer.C:
			t.Fatal("等待 SSE 事件超时")
		}
	}
}

func eventually(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

type settingsResponse struct {
	MaxRecordingConcurrency        int    `json:"max_recording_concurrency"`
	MaxConvertConcurrency          int    `json:"max_convert_concurrency"`
	MaxSendConcurrency             int    `json:"max_send_concurrency"`
	QueueCleanupDays               int    `json:"queue_cleanup_days"`
	Premium4GBUpload               bool   `json:"premium_4gb_upload"`
	SingleFileSizePercent          int    `json:"single_file_size_percent"`
	MonitorIntervalSeconds         int    `json:"monitor_interval_seconds"`
	SendTargetDisplayMode          string `json:"send_target_display_mode"`
	FFmpegPath                     string `json:"ffmpeg_path"`
	ConvertFailureAction           string `json:"convert_failure_action"`
	AutoDeleteOriginalAfterConvert bool   `json:"auto_delete_original_after_convert"`
	AutoDeleteConvertedAfterSend   bool   `json:"auto_delete_converted_after_send"`
	AutoDeleteOriginalAfterSend    bool   `json:"auto_delete_original_after_send"`
	FilenameTemplate               string `json:"filename_template"`
	DescriptionTemplate            string `json:"description_template"`
	CustomVariables                []struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	} `json:"custom_variables"`
	FFmpegStatus    string `json:"ffmpeg_status"`
	FFmpegAvailable bool   `json:"ffmpeg_available"`
}

type targetResponse struct {
	ID                             int64             `json:"id"`
	URL                            string            `json:"url"`
	Enabled                        bool              `json:"enabled"`
	TelegramAccountID              int64             `json:"telegram_account_id"`
	TelegramTargetID               int64             `json:"telegram_target_id"`
	MonitorIntervalSeconds         *int              `json:"monitor_interval_seconds"`
	AutoDeleteOriginalAfterConvert *bool             `json:"auto_delete_original_after_convert"`
	AutoDeleteConvertedAfterSend   *bool             `json:"auto_delete_converted_after_send"`
	AutoDeleteOriginalAfterSend    *bool             `json:"auto_delete_original_after_send"`
	CustomVariables                map[string]string `json:"custom_variables"`
	CreatedAt                      int64             `json:"created_at"`
	Platform                       string            `json:"platform"`
	HostName                       string            `json:"host_name"`
	RoomName                       string            `json:"room_name"`
	Live                           bool              `json:"live"`
	Listening                      bool              `json:"listening"`
	Recording                      bool              `json:"recording"`
	RecordingPreparing             bool              `json:"recording_preparing"`
	Initializing                   bool              `json:"initializing"`
	LastError                      string            `json:"last_error"`
}

type sendProgressResponse struct {
	SentFiles  int   `json:"sent_files"`
	TotalFiles int   `json:"total_files"`
	Uploaded   int64 `json:"uploaded"`
	Total      int64 `json:"total"`
	Speed      int64 `json:"speed"`
}

type queueTaskResponse struct {
	Key          string                `json:"key"`
	ID           int64                 `json:"id"`
	QueueTaskID  int64                 `json:"queue_task_id"`
	Queue        string                `json:"queue"`
	State        string                `json:"state"`
	TaskCode     string                `json:"task_code"`
	FileName     string                `json:"file_name"`
	HostName     string                `json:"host_name"`
	RoomName     string                `json:"room_name"`
	TargetURL    string                `json:"target_url"`
	Status       string                `json:"status"`
	Error        string                `json:"error"`
	FileSize     int64                 `json:"file_size"`
	CreatedAt    int64                 `json:"created_at"`
	FinishedAt   int64                 `json:"finished_at"`
	Retryable    bool                  `json:"retryable"`
	SendProgress *sendProgressResponse `json:"send_progress"`
}

type queueSectionResponse struct {
	Active  []queueTaskResponse `json:"active"`
	Queued  []queueTaskResponse `json:"queued"`
	History []queueTaskResponse `json:"history"`
}

type taskQueueResponse struct {
	Recording    queueSectionResponse           `json:"recording"`
	Convert      queueSectionResponse           `json:"convert"`
	Send         queueSectionResponse           `json:"send"`
	Associations map[string][]queueTaskResponse `json:"associations"`
}

type errorResponse struct {
	Error string `json:"error"`
}
