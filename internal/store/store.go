package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Yeqingky/RecGram/internal/templating"
)

// TargetConfig 表示监听目标相对默认配置的覆盖项, nil 表示使用默认值.
type TargetConfig struct {
	MonitorIntervalSeconds         *int              `json:"monitor_interval_seconds"`
	AutoDeleteOriginalAfterConvert *bool             `json:"auto_delete_original_after_convert"`
	AutoDeleteConvertedAfterSend   *bool             `json:"auto_delete_converted_after_send"`
	AutoDeleteOriginalAfterSend    *bool             `json:"auto_delete_original_after_send"`
	CustomVariables                map[string]string `json:"custom_variables,omitempty"`
}

// Target 表示数据库中的监听目标.
type Target struct {
	ID                int64  `json:"id"`
	URL               string `json:"url"`
	Enabled           bool   `json:"enabled"`
	TelegramAccountID int64  `json:"telegram_account_id"`
	TelegramTargetID  int64  `json:"telegram_target_id"`
	CreatedAt         int64  `json:"created_at"`
	TargetConfig
}

// RecordingFile 表示录制产生的一个原始分片文件.
type RecordingFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// RecordingOutput 表示要上传的最终文件.
type RecordingOutput struct {
	Path     string `json:"path"`
	Size     int64  `json:"size,omitempty"`
	Original bool   `json:"original,omitempty"`
	Sent     bool   `json:"sent,omitempty"`
}

// Recording 表示一条录制记录.
type Recording struct {
	ID                int64             `json:"id"`
	TargetURL         string            `json:"target_url"`
	LiveID            string            `json:"live_id"`
	Platform          string            `json:"platform"`
	HostName          string            `json:"host_name"`
	RoomName          string            `json:"room_name"`
	FilePath          string            `json:"file_path"`
	FileName          string            `json:"file_name"`
	FileSize          int64             `json:"file_size"`
	Files             []RecordingFile   `json:"files,omitempty"`
	Outputs           []RecordingOutput `json:"outputs,omitempty"`
	Status            string            `json:"status"`
	Error             string            `json:"error"`
	TelegramAccountID int64             `json:"telegram_account_id"`
	TelegramTargetID  int64             `json:"telegram_target_id"`
	TelegramChat      string            `json:"telegram_chat"`
	CreatedAt         int64             `json:"created_at"`
	UploadedAt        int64             `json:"uploaded_at"`
	ConvertedPath     string            `json:"converted_path,omitempty"`
	TaskID            int64             `json:"task_id,omitempty"`
}

// QueueHistory 表示队列任务与历史日志.
type QueueHistory struct {
	ID          int64  `json:"id"`
	Queue       string `json:"queue"`
	TaskID      int64  `json:"task_id"`
	TaskCode    string `json:"task_code"`
	RecordingID int64  `json:"recording_id"`
	FileName    string `json:"file_name"`
	HostName    string `json:"host_name"`
	RoomName    string `json:"room_name"`
	TargetURL   string `json:"target_url"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	FileSize    int64  `json:"file_size"`
	CreatedAt   int64  `json:"created_at"`
	FinishedAt  int64  `json:"finished_at"`
}

// Auth 表示本地管理员登录凭据.
type Auth struct {
	Username      string
	PasswordHash  string
	SessionSecret string
}

// TelegramAccount 表示一个 Telegram 机器人或用户账号.
type TelegramAccount struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	APIID      int    `json:"api_id"`
	APIHash    string `json:"api_hash"`
	BotToken   string `json:"bot_token"`
	Phone      string `json:"phone"`
	Authorized bool   `json:"authorized"`
	Account    string `json:"account"`
	UserID     int64  `json:"user_id"`
	Premium    bool   `json:"premium"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

// TelegramTarget 表示一个 Telegram 发送目标会话.
type TelegramTarget struct {
	ID        int64  `json:"id"`
	AccountID int64  `json:"account_id"`
	ChatID    string `json:"chat_id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
}

// ErrTelegramAccountDeleted 表示录制记录关联的 Telegram 账号已删除.
var ErrTelegramAccountDeleted = errors.New("Telegram 账号已删除")

const (
	// StandardFileSizeLimitBytes 是普通 Telegram 账号和 bot 的单文件上限.
	StandardFileSizeLimitBytes int64 = 2000 * 1024 * 1024
	// PremiumFileSizeLimitBytes 是开启大文件上传后单文件上限.
	PremiumFileSizeLimitBytes int64 = 4000 * 1024 * 1024
	// DefaultSingleFileSizePercent 是单文件大小默认百分比.
	DefaultSingleFileSizePercent = 90
	// MinSingleFileSizePercent 是单文件大小允许的最小百分比.
	MinSingleFileSizePercent = 10
	// MaxSingleFileSizePercent 是单文件大小允许的最大百分比.
	MaxSingleFileSizePercent = 95
	// ConvertFailureSendOriginal 表示转码失败后发送原始文件.
	ConvertFailureSendOriginal = "send_original"
	// ConvertFailureFail 表示转码失败后标记任务失败.
	ConvertFailureFail = "fail"
)

// ErrQueueTaskNotActionable 表示当前队列任务状态不支持该操作.
var ErrQueueTaskNotActionable = errors.New("当前任务状态不支持该操作")

// NormalizeConvertFailureAction 归一化转码失败处理配置.
func NormalizeConvertFailureAction(value string) string {
	if value == ConvertFailureFail {
		return ConvertFailureFail
	}
	return ConvertFailureSendOriginal
}

// CustomVariable 表示自定义模板变量定义.
type CustomVariable struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Settings 表示应用设置.
type Settings struct {
	MaxRecordingConcurrency        int              `json:"max_recording_concurrency"`
	MaxConvertConcurrency          int              `json:"max_convert_concurrency"`
	MaxSendConcurrency             int              `json:"max_send_concurrency"`
	QueueCleanupDays               int              `json:"queue_cleanup_days"`
	Premium4GBUpload               bool             `json:"premium_4gb_upload"`
	SingleFileSizePercent          int              `json:"single_file_size_percent"`
	MonitorIntervalSeconds         int              `json:"monitor_interval_seconds"`
	SendTargetDisplayMode          string           `json:"send_target_display_mode"`
	FFmpegPath                     string           `json:"ffmpeg_path"`
	ConvertFailureAction           string           `json:"convert_failure_action"`
	AutoDeleteOriginalAfterConvert bool             `json:"auto_delete_original_after_convert"`
	AutoDeleteConvertedAfterSend   bool             `json:"auto_delete_converted_after_send"`
	AutoDeleteOriginalAfterSend    bool             `json:"auto_delete_original_after_send"`
	FilenameTemplate               string           `json:"filename_template"`
	DescriptionTemplate            string           `json:"description_template"`
	CustomVariables                []CustomVariable `json:"custom_variables"`
}

func normalizedSingleFileSizePercent(percent int) int {
	if percent < MinSingleFileSizePercent || percent > MaxSingleFileSizePercent {
		return DefaultSingleFileSizePercent
	}
	return percent
}

// SingleFileSizeLimitBytes 返回普通账号单文件目标和录制分片上限.
func (s Settings) SingleFileSizeLimitBytes() int64 {
	percent := normalizedSingleFileSizePercent(s.SingleFileSizePercent)
	return StandardFileSizeLimitBytes * int64(percent) / 100
}

// AccountUploadLimitBytes 返回指定账号实际可上传的单文件上限.
func (s Settings) AccountUploadLimitBytes(premium bool) int64 {
	if premium && s.Premium4GBUpload {
		return PremiumFileSizeLimitBytes
	}
	return StandardFileSizeLimitBytes
}

// SingleFileSizeLimitForAccountBytes 返回指定账号对应的单文件目标上限.
func (s Settings) SingleFileSizeLimitForAccountBytes(premium bool) int64 {
	percent := normalizedSingleFileSizePercent(s.SingleFileSizePercent)
	return s.AccountUploadLimitBytes(premium) * int64(percent) / 100
}

// Store 封装 SQLite 数据访问.
type Store struct {
	db *sql.DB
}

// Open 打开并初始化 SQLite 数据库.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return s, nil
}

// Close 关闭数据库.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) initSchema() error {
	schema := `
CREATE TABLE IF NOT EXISTS targets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	url TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	telegram_account_id INTEGER NOT NULL DEFAULT 0,
	telegram_target_id INTEGER NOT NULL DEFAULT 0,
	monitor_interval_seconds INTEGER NOT NULL DEFAULT 0,
	auto_delete_original_after_convert INTEGER NOT NULL DEFAULT -1,
	auto_delete_converted_after_send INTEGER NOT NULL DEFAULT -1,
	auto_delete_original_after_send INTEGER NOT NULL DEFAULT -1,
	custom_variables_json TEXT NOT NULL DEFAULT '{}',
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS recordings (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	target_url TEXT NOT NULL DEFAULT '',
	live_id TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '',
	host_name TEXT NOT NULL DEFAULT '',
	room_name TEXT NOT NULL DEFAULT '',
	file_path TEXT NOT NULL UNIQUE,
	file_name TEXT NOT NULL,
	file_size INTEGER NOT NULL DEFAULT 0,
	files_json TEXT NOT NULL DEFAULT '',
	outputs_json TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'skipped',
	error TEXT NOT NULL DEFAULT '',
	telegram_account_id INTEGER NOT NULL DEFAULT 0,
	telegram_target_id INTEGER NOT NULL DEFAULT 0,
	telegram_chat TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	uploaded_at INTEGER NOT NULL DEFAULT 0,
	converted_path TEXT NOT NULL DEFAULT '',
	task_id INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_recordings_status ON recordings(status);

CREATE TABLE IF NOT EXISTS queue_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	queue TEXT NOT NULL,
	task_id INTEGER NOT NULL DEFAULT 0,
	task_code TEXT NOT NULL DEFAULT '',
	recording_id INTEGER NOT NULL DEFAULT 0,
	file_name TEXT NOT NULL DEFAULT '',
	host_name TEXT NOT NULL DEFAULT '',
	room_name TEXT NOT NULL DEFAULT '',
	target_url TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	finished_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_queue_history_queue_finished ON queue_history(queue, finished_at);

CREATE TABLE IF NOT EXISTS telegram_accounts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'bot',
	api_id INTEGER NOT NULL DEFAULT 0,
	api_hash TEXT NOT NULL DEFAULT '',
	bot_token TEXT NOT NULL DEFAULT '',
	phone TEXT NOT NULL DEFAULT '',
	authorized INTEGER NOT NULL DEFAULT 0,
	account TEXT NOT NULL DEFAULT '',
	user_id INTEGER NOT NULL DEFAULT 0,
	premium INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS telegram_targets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id INTEGER NOT NULL,
	chat_id TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	UNIQUE(account_id, chat_id)
);

CREATE TABLE IF NOT EXISTS telegram_sessions (
	account_id INTEGER PRIMARY KEY,
	fingerprint TEXT NOT NULL DEFAULT '',
	session BLOB NOT NULL,
	updated_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_auth (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	username TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	session_secret TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("初始化数据库结构失败: %w", err)
	}
	for _, col := range []struct{ table, name, definition string }{
		{"targets", "telegram_account_id", "INTEGER NOT NULL DEFAULT 0"},
		{"targets", "telegram_target_id", "INTEGER NOT NULL DEFAULT 0"},
		{"targets", "monitor_interval_seconds", "INTEGER NOT NULL DEFAULT 0"},
		{"targets", "auto_delete_original_after_convert", "INTEGER NOT NULL DEFAULT -1"},
		{"targets", "auto_delete_converted_after_send", "INTEGER NOT NULL DEFAULT -1"},
		{"targets", "auto_delete_original_after_send", "INTEGER NOT NULL DEFAULT -1"},
		{"targets", "custom_variables_json", "TEXT NOT NULL DEFAULT '{}'"},
		{"recordings", "telegram_account_id", "INTEGER NOT NULL DEFAULT 0"},
		{"recordings", "telegram_target_id", "INTEGER NOT NULL DEFAULT 0"},
		{"recordings", "telegram_chat", "TEXT NOT NULL DEFAULT ''"},
		{"recordings", "converted_path", "TEXT NOT NULL DEFAULT ''"},
		{"recordings", "files_json", "TEXT NOT NULL DEFAULT ''"},
		{"recordings", "outputs_json", "TEXT NOT NULL DEFAULT ''"},
		{"recordings", "task_id", "INTEGER NOT NULL DEFAULT 0"},
		{"queue_history", "task_id", "INTEGER NOT NULL DEFAULT 0"},
		{"queue_history", "task_code", "TEXT NOT NULL DEFAULT ''"},
		{"telegram_targets", "title", "TEXT NOT NULL DEFAULT ''"},
		{"telegram_accounts", "authorized", "INTEGER NOT NULL DEFAULT 0"},
		{"telegram_accounts", "account", "TEXT NOT NULL DEFAULT ''"},
		{"telegram_accounts", "user_id", "INTEGER NOT NULL DEFAULT 0"},
		{"telegram_accounts", "premium", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := s.ensureColumn(col.table, col.name, col.definition); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_queue_history_task_code
		ON queue_history(task_code) WHERE queue = 'recording' AND task_code <> ''`); err != nil {
		return err
	}
	if err := s.ensureSessionSchema(); err != nil {
		return err
	}
	if err := s.backfillQueueTasks(); err != nil {
		return err
	}
	if err := s.backfillInterruptedQueueTasks(); err != nil {
		return err
	}
	return s.clearDefaultTargetOverrides()
}

func (s *Store) backfillInterruptedQueueTasks() error {
	_, err := s.db.Exec(`UPDATE queue_history SET status = 'interrupted'
		WHERE queue = 'recording' AND status = 'failed' AND file_size > 0`)
	return err
}

func (s *Store) clearDefaultTargetOverrides() error {
	settings, err := s.GetSettings()
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE targets SET monitor_interval_seconds = 0 WHERE monitor_interval_seconds = ?`, settings.MonitorIntervalSeconds); err != nil {
		return err
	}
	for _, item := range []struct {
		column string
		value  int
	}{
		{"auto_delete_original_after_convert", boolInt(settings.AutoDeleteOriginalAfterConvert)},
		{"auto_delete_converted_after_send", boolInt(settings.AutoDeleteConvertedAfterSend)},
		{"auto_delete_original_after_send", boolInt(settings.AutoDeleteOriginalAfterSend)},
	} {
		if _, err := s.db.Exec(fmt.Sprintf(`UPDATE targets SET %s = -1 WHERE %s = ?`, item.column, item.column), item.value); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ensureColumn(table, name, definition string) error {
	exists, err := s.columnExists(table, name)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, name, definition))
	return err
}

func (s *Store) columnExists(table, name string) (bool, error) {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var columnName, columnType string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &columnName, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return false, err
		}
		if columnName == name {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) ensureSessionSchema() error {
	hasAccountID, err := s.columnExists("telegram_sessions", "account_id")
	if err != nil {
		return err
	}
	if hasAccountID {
		return nil
	}
	if _, err := s.db.Exec(`DROP TABLE telegram_sessions`); err != nil {
		return err
	}
	_, err = s.db.Exec(`CREATE TABLE telegram_sessions (
		account_id INTEGER PRIMARY KEY,
		fingerprint TEXT NOT NULL DEFAULT '',
		session BLOB NOT NULL,
		updated_at INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

const targetColumns = `id, url, enabled, telegram_account_id, telegram_target_id, monitor_interval_seconds, auto_delete_original_after_convert, auto_delete_converted_after_send, auto_delete_original_after_send, created_at, custom_variables_json`

func scanTarget(scanner interface{ Scan(...any) error }) (Target, error) {
	var target Target
	var enabled, monitorInterval int
	var autoDeleteOriginalAfterConvert, autoDeleteConvertedAfterSend, autoDeleteOriginalAfterSend int
	var customVariablesJSON string
	err := scanner.Scan(&target.ID, &target.URL, &enabled, &target.TelegramAccountID, &target.TelegramTargetID,
		&monitorInterval, &autoDeleteOriginalAfterConvert, &autoDeleteConvertedAfterSend, &autoDeleteOriginalAfterSend, &target.CreatedAt, &customVariablesJSON)
	if err != nil {
		return Target{}, err
	}
	target.Enabled = enabled != 0
	if monitorInterval > 0 {
		value := monitorInterval
		target.MonitorIntervalSeconds = &value
	}
	if autoDeleteOriginalAfterConvert >= 0 {
		value := autoDeleteOriginalAfterConvert != 0
		target.AutoDeleteOriginalAfterConvert = &value
	}
	if autoDeleteConvertedAfterSend >= 0 {
		value := autoDeleteConvertedAfterSend != 0
		target.AutoDeleteConvertedAfterSend = &value
	}
	if autoDeleteOriginalAfterSend >= 0 {
		value := autoDeleteOriginalAfterSend != 0
		target.AutoDeleteOriginalAfterSend = &value
	}
	target.CustomVariables = map[string]string{}
	if strings.TrimSpace(customVariablesJSON) != "" {
		if err := json.Unmarshal([]byte(customVariablesJSON), &target.CustomVariables); err != nil {
			return Target{}, fmt.Errorf("解析监听目标自定义变量失败: %w", err)
		}
		if target.CustomVariables == nil {
			target.CustomVariables = map[string]string{}
		}
	}
	return target, nil
}

// ListTargets 返回全部监听目标.
func (s *Store) ListTargets() ([]Target, error) {
	rows, err := s.db.Query(`SELECT ` + targetColumns + ` FROM targets ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := make([]Target, 0)
	for rows.Next() {
		target, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

// GetTarget 按 ID 查询监听目标.
func (s *Store) GetTarget(id int64) (Target, error) {
	return scanTarget(s.db.QueryRow(`SELECT `+targetColumns+` FROM targets WHERE id = ?`, id))
}

// GetTargetByURL 按直播间地址查询监听目标.
func (s *Store) GetTargetByURL(url string) (Target, error) {
	return scanTarget(s.db.QueryRow(`SELECT `+targetColumns+` FROM targets WHERE url = ?`, url))
}

// AddTarget 新增监听目标.
func (s *Store) AddTarget(url string, enabled bool) (Target, error) {
	createdAt := time.Now().Unix()
	enabledInt := boolInt(enabled)
	res, err := s.db.Exec(`INSERT INTO targets (url, enabled, created_at) VALUES (?, ?, ?)`, url, enabledInt, createdAt)
	if err != nil {
		return Target{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Target{}, err
	}
	return Target{ID: id, URL: url, Enabled: enabled, CreatedAt: createdAt, TargetConfig: TargetConfig{CustomVariables: map[string]string{}}}, nil
}

// RemoveTarget 删除监听目标.
func (s *Store) RemoveTarget(id int64) error {
	res, err := s.db.Exec(`DELETE FROM targets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetTargetEnabled 更新监听目标启用状态.
func (s *Store) SetTargetEnabled(id int64, enabled bool) (Target, error) {
	res, err := s.db.Exec(`UPDATE targets SET enabled = ? WHERE id = ?`, boolInt(enabled), id)
	if err != nil {
		return Target{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Target{}, err
	}
	if affected == 0 {
		return Target{}, sql.ErrNoRows
	}
	return s.GetTarget(id)
}

// SetTargetTelegram 更新监听目标关联的 Telegram 账号与发送目标.
func (s *Store) SetTargetTelegram(id, accountID, targetID int64) (Target, error) {
	res, err := s.db.Exec(`UPDATE targets SET telegram_account_id = ?, telegram_target_id = ? WHERE id = ?`, accountID, targetID, id)
	if err != nil {
		return Target{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Target{}, err
	}
	if affected == 0 {
		return Target{}, sql.ErrNoRows
	}
	return s.GetTarget(id)
}

// SetTargetConfig 更新监听目标的独立配置覆盖项, nil 表示使用默认值.
func (s *Store) SetTargetConfig(id int64, config TargetConfig) (Target, error) {
	monitorInterval := 0
	if config.MonitorIntervalSeconds != nil {
		monitorInterval = *config.MonitorIntervalSeconds
	}
	autoDeleteOriginalAfterConvert := -1
	if config.AutoDeleteOriginalAfterConvert != nil {
		autoDeleteOriginalAfterConvert = boolInt(*config.AutoDeleteOriginalAfterConvert)
	}
	autoDeleteConvertedAfterSend := -1
	if config.AutoDeleteConvertedAfterSend != nil {
		autoDeleteConvertedAfterSend = boolInt(*config.AutoDeleteConvertedAfterSend)
	}
	autoDeleteOriginalAfterSend := -1
	if config.AutoDeleteOriginalAfterSend != nil {
		autoDeleteOriginalAfterSend = boolInt(*config.AutoDeleteOriginalAfterSend)
	}
	var customVariablesArg any
	if config.CustomVariables != nil {
		data, err := json.Marshal(config.CustomVariables)
		if err != nil {
			return Target{}, err
		}
		customVariablesArg = string(data)
	}
	res, err := s.db.Exec(`UPDATE targets SET monitor_interval_seconds = ?,
		auto_delete_original_after_convert = ?, auto_delete_converted_after_send = ?, auto_delete_original_after_send = ?,
		custom_variables_json = COALESCE(?, custom_variables_json) WHERE id = ?`,
		monitorInterval,
		autoDeleteOriginalAfterConvert, autoDeleteConvertedAfterSend, autoDeleteOriginalAfterSend, customVariablesArg, id)
	if err != nil {
		return Target{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Target{}, err
	}
	if affected == 0 {
		return Target{}, sql.ErrNoRows
	}
	return s.GetTarget(id)
}

// InsertRecording 插入录制记录, 文件路径重复时忽略.
func (s *Store) InsertRecording(rec Recording) (int64, bool, error) {
	if rec.CreatedAt == 0 {
		rec.CreatedAt = time.Now().Unix()
	}
	if len(rec.Files) == 0 && rec.FilePath != "" {
		rec.Files = []RecordingFile{{Path: rec.FilePath, Size: rec.FileSize}}
	}
	if len(rec.Files) > 0 {
		rec.FilePath = rec.Files[0].Path
		rec.FileName = filepath.Base(rec.Files[0].Path)
		rec.FileSize = 0
		for _, file := range rec.Files {
			rec.FileSize += file.Size
		}
	}
	filesJSON, err := json.Marshal(rec.Files)
	if err != nil {
		return 0, false, err
	}
	outputsJSON, err := json.Marshal(rec.Outputs)
	if err != nil {
		return 0, false, err
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO recordings
		(target_url, live_id, platform, host_name, room_name, file_path, file_name, file_size, files_json, outputs_json, status, error,
		 telegram_account_id, telegram_target_id, telegram_chat, created_at, uploaded_at, converted_path, task_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.TargetURL, rec.LiveID, rec.Platform, rec.HostName, rec.RoomName,
		rec.FilePath, rec.FileName, rec.FileSize, string(filesJSON), string(outputsJSON), rec.Status, rec.Error,
		rec.TelegramAccountID, rec.TelegramTargetID, rec.TelegramChat, rec.CreatedAt, rec.UploadedAt,
		rec.ConvertedPath, rec.TaskID)
	if err != nil {
		return 0, false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	if affected == 0 {
		return 0, false, nil
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

const recordingColumns = `id, target_url, live_id, platform, host_name, room_name, file_path, file_name, file_size,
	files_json, outputs_json, status, error, telegram_account_id, telegram_target_id, telegram_chat, created_at, uploaded_at, converted_path, task_id`

func scanRecording(scanner interface{ Scan(...any) error }) (Recording, error) {
	var rec Recording
	var filesJSON, outputsJSON string
	err := scanner.Scan(&rec.ID, &rec.TargetURL, &rec.LiveID, &rec.Platform, &rec.HostName, &rec.RoomName,
		&rec.FilePath, &rec.FileName, &rec.FileSize, &filesJSON, &outputsJSON, &rec.Status, &rec.Error,
		&rec.TelegramAccountID, &rec.TelegramTargetID, &rec.TelegramChat, &rec.CreatedAt, &rec.UploadedAt,
		&rec.ConvertedPath, &rec.TaskID)
	if err != nil {
		return Recording{}, err
	}
	if filesJSON != "" {
		if err := json.Unmarshal([]byte(filesJSON), &rec.Files); err != nil {
			return Recording{}, fmt.Errorf("解析录制分片失败: %w", err)
		}
	}
	if outputsJSON != "" {
		if err := json.Unmarshal([]byte(outputsJSON), &rec.Outputs); err != nil {
			return Recording{}, fmt.Errorf("解析录制输出失败: %w", err)
		}
	}
	if len(rec.Files) == 0 && rec.FilePath != "" {
		rec.Files = []RecordingFile{{Path: rec.FilePath, Size: rec.FileSize}}
	}
	if len(rec.Outputs) == 0 {
		switch {
		case rec.ConvertedPath != "":
			rec.Outputs = []RecordingOutput{{Path: rec.ConvertedPath}}
		case rec.Status == "ready" || rec.Status == "sent":
			for _, file := range rec.Files {
				rec.Outputs = append(rec.Outputs, RecordingOutput{Path: file.Path, Size: file.Size, Original: true})
			}
		}
	}
	return rec, err
}

// GetRecording 按 ID 查询录制记录.
func (s *Store) GetRecording(id int64) (Recording, error) {
	return scanRecording(s.db.QueryRow(`SELECT `+recordingColumns+` FROM recordings WHERE id = ?`, id))
}

func (s *Store) queryRecordings(query string, args ...any) ([]Recording, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	recordings := make([]Recording, 0)
	for rows.Next() {
		rec, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		recordings = append(recordings, rec)
	}
	return recordings, rows.Err()
}

// SetRecordingTaskID 绑定录制记录所属的录制队列任务.
func (s *Store) SetRecordingTaskID(id, taskID int64) error {
	_, err := s.db.Exec(`UPDATE recordings SET task_id = ? WHERE id = ?`, taskID, id)
	return err
}

// PendingRecordings 返回待处理的录制记录.
func (s *Store) PendingRecordings(limit int) ([]Recording, error) {
	if limit <= 0 {
		limit = 10
	}
	return s.queryRecordings(`SELECT `+recordingColumns+` FROM recordings WHERE status = 'pending' ORDER BY id ASC LIMIT ?`, limit)
}

// UnfinishedRecordings 返回待转码或待发送的录制记录.
func (s *Store) UnfinishedRecordings(limit int) ([]Recording, error) {
	return s.UnfinishedRecordingsAfter(0, limit)
}

// UnfinishedRecordingsAfter 返回 ID 大于 afterID 的待转码或待发送录制记录.
func (s *Store) UnfinishedRecordingsAfter(afterID int64, limit int) ([]Recording, error) {
	if limit <= 0 {
		limit = 10
	}
	return s.queryRecordings(`SELECT `+recordingColumns+` FROM recordings
		WHERE status IN ('pending', 'ready') AND id > ? ORDER BY id ASC LIMIT ?`, afterID, limit)
}

// ResetUploadingRecordings 将中断的转码或发送任务恢复为待处理.
func (s *Store) ResetUploadingRecordings() error {
	_, err := s.db.Exec(`UPDATE recordings
		SET status = CASE WHEN status = 'uploading' THEN 'ready' ELSE 'pending' END, error = ''
		WHERE status IN ('converting', 'uploading')`)
	return err
}

// FailOrphanedRecordings 将仍指向已删除 Telegram 账号的未结束录制记录及队列任务标记为失败.
func (s *Store) FailOrphanedRecordings(now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	message := ErrTelegramAccountDeleted.Error()
	if _, err := tx.Exec(`UPDATE recordings SET status = 'failed', error = ?
		WHERE status IN ('pending', 'converting', 'ready', 'uploading', 'paused')
			AND telegram_account_id > 0
			AND NOT EXISTS (SELECT 1 FROM telegram_accounts WHERE id = recordings.telegram_account_id)`, message); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE queue_history SET status = 'failed', message = ?, finished_at = ?
		WHERE finished_at = 0 AND queue IN ('convert', 'send')
			AND recording_id IN (
				SELECT id FROM recordings
				WHERE telegram_account_id > 0 AND status = 'failed' AND error = ?
					AND NOT EXISTS (SELECT 1 FROM telegram_accounts WHERE id = recordings.telegram_account_id)
			)`, message, now, message); err != nil {
		return err
	}
	return tx.Commit()
}

// RecoverInterruptedQueueTasks 恢复服务重启时中断的队列任务.
func (s *Store) RecoverInterruptedQueueTasks(now int64) error {
	if _, err := s.db.Exec(`UPDATE queue_history SET status = 'failed', message = '服务重启', finished_at = ?
		WHERE queue = 'recording' AND finished_at = 0`, now); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE queue_history SET status = 'queued'
		WHERE queue IN ('convert', 'send') AND finished_at = 0 AND status IN ('converting', 'uploading')`)
	return err
}

// UpdateRecordingStatus 更新录制记录任务状态.
func (s *Store) UpdateRecordingStatus(id int64, status, errMsg string, uploadedAt int64) error {
	_, err := s.db.Exec(`UPDATE recordings SET status = ?, error = ?, uploaded_at = ? WHERE id = ?`, status, errMsg, uploadedAt, id)
	return err
}

// SetRecordingConverted 保存转码结果并将记录置为待发送.
func (s *Store) SetRecordingConverted(id int64, outputs []RecordingOutput) error {
	outputsJSON, err := json.Marshal(outputs)
	if err != nil {
		return err
	}
	convertedPath := ""
	if len(outputs) > 0 && !outputs[0].Original {
		convertedPath = outputs[0].Path
	}
	res, err := s.db.Exec(`UPDATE recordings SET status = 'ready', error = '', outputs_json = ?, converted_path = ?, uploaded_at = 0
		WHERE id = ? AND (telegram_account_id <= 0 OR EXISTS (SELECT 1 FROM telegram_accounts WHERE id = recordings.telegram_account_id))`,
		string(outputsJSON), convertedPath, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrTelegramAccountDeleted
	}
	return nil
}

// MarkRecordingReady 保存原始分片输出并将记录置为待发送.
func (s *Store) MarkRecordingReady(id int64, outputs []RecordingOutput) error {
	outputsJSON, err := json.Marshal(outputs)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE recordings SET status = 'ready', error = '', outputs_json = ?, converted_path = '', uploaded_at = 0
		WHERE id = ? AND (telegram_account_id <= 0 OR EXISTS (SELECT 1 FROM telegram_accounts WHERE id = recordings.telegram_account_id))`,
		string(outputsJSON), id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrTelegramAccountDeleted
	}
	return nil
}

// MarkRecordingOutputSent 保存单个上传输出已发送的状态.
func (s *Store) MarkRecordingOutputSent(id int64, index int) error {
	rec, err := s.GetRecording(id)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(rec.Outputs) {
		return errors.New("录制输出索引无效")
	}
	rec.Outputs[index].Sent = true
	outputsJSON, err := json.Marshal(rec.Outputs)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE recordings SET outputs_json = ? WHERE id = ?`, string(outputsJSON), id)
	return err
}

// RetryRecording 将失败或跳过的记录重新设为待处理, 更新发送目标快照,
// 并复用指定的 (未指定时为最近一条) 失败或未发送的发送队列任务行, 将其重置为排队中.
func (s *Store) RetryRecording(id, accountID, targetID int64, chat string, queueTaskID int64) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE recordings SET status = 'pending', error = '', uploaded_at = 0,
		telegram_account_id = ?, telegram_target_id = ?, telegram_chat = ?
		WHERE id = ? AND status IN ('failed', 'skipped')`, accountID, targetID, chat, id)
	if err != nil {
		return 0, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	var taskRowID int64
	if queueTaskID > 0 {
		err = tx.QueryRow(`SELECT id FROM queue_history
			WHERE id = ? AND queue = 'send' AND recording_id = ? AND status IN ('failed', 'skipped')`,
			queueTaskID, id).Scan(&taskRowID)
	} else {
		err = tx.QueryRow(`SELECT id FROM queue_history
			WHERE queue = 'send' AND recording_id = ? AND status IN ('failed', 'skipped')
			ORDER BY id DESC LIMIT 1`, id).Scan(&taskRowID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if queueTaskID > 0 && taskRowID == 0 {
		return 0, sql.ErrNoRows
	}
	if taskRowID > 0 {
		if _, err := tx.Exec(`UPDATE queue_history
			SET status = 'queued', message = '', finished_at = 0, created_at = ?
			WHERE id = ?`, time.Now().Unix(), taskRowID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return taskRowID, nil
}

const queueHistoryColumns = `id, queue, task_id, task_code, recording_id, file_name, host_name, room_name, target_url, status, message, file_size, created_at, finished_at`

func scanQueueHistory(scanner interface{ Scan(...any) error }) (QueueHistory, error) {
	var item QueueHistory
	err := scanner.Scan(&item.ID, &item.Queue, &item.TaskID, &item.TaskCode, &item.RecordingID, &item.FileName, &item.HostName,
		&item.RoomName, &item.TargetURL, &item.Status, &item.Message, &item.FileSize, &item.CreatedAt, &item.FinishedAt)
	return item, err
}

const taskCodeAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

func generateTaskCode() (string, error) {
	code := make([]byte, 6)
	limit := big.NewInt(int64(len(taskCodeAlphabet)))
	for index := range code {
		value, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		code[index] = taskCodeAlphabet[value.Int64()]
	}
	return string(code), nil
}

func (s *Store) insertQueueTask(item QueueHistory) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO queue_history
		(queue, task_id, task_code, recording_id, file_name, host_name, room_name, target_url, status, message, file_size, created_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.Queue, item.TaskID, item.TaskCode, item.RecordingID, item.FileName, item.HostName, item.RoomName, item.TargetURL,
		item.Status, item.Message, item.FileSize, item.CreatedAt, item.FinishedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateQueueTask 创建队列任务, 返回任务行 ID.
func (s *Store) CreateQueueTask(item QueueHistory) (int64, error) {
	if item.CreatedAt == 0 {
		item.CreatedAt = time.Now().Unix()
	}
	if item.Queue == "recording" && item.TaskCode == "" {
		for attempt := 0; attempt < 20; attempt++ {
			code, err := generateTaskCode()
			if err != nil {
				return 0, err
			}
			item.TaskCode = code
			id, err := s.insertQueueTask(item)
			if err == nil {
				return id, nil
			}
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				continue
			}
			return 0, err
		}
		return 0, errors.New("生成任务编号失败")
	}
	if item.TaskCode == "" && item.TaskID > 0 {
		if root, err := s.GetQueueTask(item.TaskID); err == nil {
			item.TaskCode = root.TaskCode
		}
	}
	return s.insertQueueTask(item)
}

// UpdateQueueTask 更新队列任务状态与结束时间.
func (s *Store) UpdateQueueTask(id int64, status, message string, finishedAt int64) error {
	_, err := s.db.Exec(`UPDATE queue_history SET status = ?, message = ?, finished_at = ? WHERE id = ?`, status, message, finishedAt, id)
	return err
}

// UpdateRecordingQueueTask 更新录制队列任务的状态与文件名.
func (s *Store) UpdateRecordingQueueTask(id int64, status, fileName string) error {
	_, err := s.db.Exec(`UPDATE queue_history SET status = ?, file_name = ? WHERE id = ?`, status, fileName, id)
	return err
}

// FinishRecordingQueueTask 更新录制队列任务的完成信息.
func (s *Store) FinishRecordingQueueTask(id, recordingID int64, fileName string, fileSize int64, hostName, roomName, targetURL string, finishedAt int64) error {
	_, err := s.db.Exec(`UPDATE queue_history
		SET status = 'completed', message = '', recording_id = ?, file_name = ?, file_size = ?,
			host_name = ?, room_name = ?, target_url = ?, finished_at = ?
		WHERE id = ?`,
		recordingID, fileName, fileSize, hostName, roomName, targetURL, finishedAt, id)
	return err
}

// GetQueueTask 按行 ID 查询队列任务.
func (s *Store) GetQueueTask(id int64) (QueueHistory, error) {
	return scanQueueHistory(s.db.QueryRow(`SELECT `+queueHistoryColumns+` FROM queue_history WHERE id = ?`, id))
}

// GetUnfinishedRecordingQueueTaskByURL 查询指定直播间的未结束录制任务.
func (s *Store) GetUnfinishedRecordingQueueTaskByURL(url string) (QueueHistory, error) {
	return scanQueueHistory(s.db.QueryRow(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = 'recording' AND target_url = ? AND finished_at = 0 ORDER BY id DESC LIMIT 1`, url))
}

// GetRecordingQueueTaskByRecording 查询录制记录关联的录制任务.
func (s *Store) GetRecordingQueueTaskByRecording(recordingID int64) (QueueHistory, error) {
	return scanQueueHistory(s.db.QueryRow(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = 'recording' AND recording_id = ? ORDER BY id DESC LIMIT 1`, recordingID))
}

// GetRecordingQueueTaskByCode 按前端随机任务编号查询录制任务.
func (s *Store) GetRecordingQueueTaskByCode(code string) (QueueHistory, error) {
	return scanQueueHistory(s.db.QueryRow(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = 'recording' AND task_code = ?`, code))
}

// GetUnfinishedQueueTaskByRecording 查询指定录制记录在某个队列中的未结束任务.
func (s *Store) GetUnfinishedQueueTaskByRecording(queue string, recordingID int64) (QueueHistory, error) {
	return scanQueueHistory(s.db.QueryRow(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = ? AND recording_id = ? AND finished_at = 0 ORDER BY id DESC LIMIT 1`, queue, recordingID))
}

// ListUnfinishedQueueTasks 返回某个队列全部未结束任务.
func (s *Store) ListUnfinishedQueueTasks(queue string) ([]QueueHistory, error) {
	rows, err := s.db.Query(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = ? AND finished_at = 0 ORDER BY id ASC`, queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]QueueHistory, 0)
	for rows.Next() {
		task, err := scanQueueHistory(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

// ListFinishedQueueTasks 返回某个队列最近完成的历史任务.
func (s *Store) ListFinishedQueueTasks(queue string, limit int) ([]QueueHistory, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE queue = ? AND finished_at > 0 ORDER BY finished_at DESC, id DESC LIMIT ?`, queue, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]QueueHistory, 0)
	for rows.Next() {
		task, err := scanQueueHistory(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

// DeleteUnfinishedQueueTasks 删除指定录制记录在某个队列中的未结束任务.
func (s *Store) DeleteUnfinishedQueueTasks(queue string, recordingID int64) error {
	_, err := s.db.Exec(`DELETE FROM queue_history WHERE queue = ? AND recording_id = ? AND finished_at = 0`, queue, recordingID)
	return err
}

// PauseQueueTask 将正在运行的转码/发送任务暂停.
func (s *Store) PauseQueueTask(queue string, taskID, recordingID int64) error {
	activeStatus := ""
	switch queue {
	case "convert":
		activeStatus = "converting"
	case "send":
		activeStatus = "uploading"
	default:
		return ErrQueueTaskNotActionable
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE queue_history SET status = 'paused', message = ''
		WHERE id = ? AND queue = ? AND recording_id = ? AND finished_at = 0 AND status = ?`,
		taskID, queue, recordingID, activeStatus)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrQueueTaskNotActionable
	}
	res, err = tx.Exec(`UPDATE recordings SET status = 'paused', error = '', uploaded_at = 0
		WHERE id = ? AND status = ?`, recordingID, activeStatus)
	if err != nil {
		return err
	}
	affected, err = res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrQueueTaskNotActionable
	}
	return tx.Commit()
}

// ResumeQueueTask 将已暂停的转码/发送任务重新放回队列.
func (s *Store) ResumeQueueTask(queue string, taskID, recordingID int64) error {
	recordingStatus := ""
	switch queue {
	case "convert":
		recordingStatus = "pending"
	case "send":
		recordingStatus = "ready"
	default:
		return ErrQueueTaskNotActionable
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE queue_history SET status = 'queued', message = ''
		WHERE id = ? AND queue = ? AND recording_id = ? AND finished_at = 0 AND status = 'paused'`,
		taskID, queue, recordingID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrQueueTaskNotActionable
	}
	res, err = tx.Exec(`UPDATE recordings SET status = ?, error = '', uploaded_at = 0
		WHERE id = ? AND status = 'paused'`, recordingStatus, recordingID)
	if err != nil {
		return err
	}
	affected, err = res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrQueueTaskNotActionable
	}
	return tx.Commit()
}

// RetryConvertTask 重试失败的转码任务并清空旧的转码输出.
func (s *Store) RetryConvertTask(taskID int64) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var recordingID, finishedAt int64
	var status string
	if err := tx.QueryRow(`SELECT recording_id, status, finished_at FROM queue_history
		WHERE id = ? AND queue = 'convert'`, taskID).Scan(&recordingID, &status, &finishedAt); err != nil {
		return 0, err
	}
	if status != "failed" || finishedAt == 0 || recordingID <= 0 {
		return 0, ErrQueueTaskNotActionable
	}
	if _, err := tx.Exec(`DELETE FROM queue_history
		WHERE queue = 'send' AND recording_id = ? AND finished_at = 0`, recordingID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE queue_history SET status = 'queued', message = '', finished_at = 0, created_at = ?
		WHERE id = ? AND queue = 'convert'`, time.Now().Unix(), taskID); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`UPDATE recordings SET status = 'pending', error = '', outputs_json = '', converted_path = '', uploaded_at = 0
		WHERE id = ?`, recordingID)
	if err != nil {
		return 0, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return recordingID, nil
}

// DeleteQueueTask 删除已暂停或已结束的转码/发送队列任务.
func (s *Store) DeleteQueueTask(taskID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var queue, status string
	var recordingID, finishedAt int64
	if err := tx.QueryRow(`SELECT queue, recording_id, status, finished_at FROM queue_history WHERE id = ?`, taskID).
		Scan(&queue, &recordingID, &status, &finishedAt); err != nil {
		return err
	}
	if queue != "convert" && queue != "send" {
		return ErrQueueTaskNotActionable
	}
	paused := finishedAt == 0 && status == "paused"
	finished := finishedAt > 0 && (status == "failed" || status == "completed" || status == "sent" || status == "skipped")
	if !paused && !finished {
		return ErrQueueTaskNotActionable
	}
	if paused && recordingID > 0 {
		if _, err := tx.Exec(`UPDATE recordings SET status = 'failed', error = '任务已删除', uploaded_at = 0
			WHERE id = ? AND status = 'paused'`, recordingID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM queue_history WHERE id = ?`, taskID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListTaskAssociations 返回录制任务及其关联的转码/发送任务.
func (s *Store) ListTaskAssociations(taskID int64) ([]QueueHistory, error) {
	rows, err := s.db.Query(`SELECT `+queueHistoryColumns+` FROM queue_history
		WHERE id = ? OR task_id = ?
		ORDER BY CASE queue WHEN 'recording' THEN 0 WHEN 'convert' THEN 1 ELSE 2 END, id ASC`, taskID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]QueueHistory, 0)
	for rows.Next() {
		task, err := scanQueueHistory(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

// ListQueueTasksByCodes 批量返回任务编号对应的全部关联任务.
func (s *Store) ListQueueTasksByCodes(codes []string) ([]QueueHistory, error) {
	tasks := make([]QueueHistory, 0)
	const chunkSize = 500
	for start := 0; start < len(codes); start += chunkSize {
		end := start + chunkSize
		if end > len(codes) {
			end = len(codes)
		}
		chunk := codes[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, code := range chunk {
			args = append(args, code)
		}
		rows, err := s.db.Query(`SELECT `+queueHistoryColumns+` FROM queue_history
			WHERE task_code IN (`+placeholders+`)
			ORDER BY CASE queue WHEN 'recording' THEN 0 WHEN 'convert' THEN 1 ELSE 2 END, id ASC`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			task, err := scanQueueHistory(rows)
			if err != nil {
				_ = rows.Close()
				return nil, err
			}
			tasks = append(tasks, task)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return tasks, nil
}

func (s *Store) backfillQueueTasks() error {
	recordings, err := s.queryRecordings(`SELECT ` + recordingColumns + ` FROM recordings r
		WHERE NOT EXISTS (SELECT 1 FROM queue_history h WHERE h.queue = 'recording' AND h.recording_id = r.id)
		ORDER BY r.id ASC`)
	if err != nil {
		return err
	}
	for _, rec := range recordings {
		id, err := s.CreateQueueTask(QueueHistory{
			Queue:       "recording",
			RecordingID: rec.ID,
			FileName:    rec.FileName,
			HostName:    rec.HostName,
			RoomName:    rec.RoomName,
			TargetURL:   rec.TargetURL,
			Status:      "completed",
			FileSize:    rec.FileSize,
			CreatedAt:   rec.CreatedAt,
			FinishedAt:  rec.CreatedAt,
		})
		if err != nil {
			return err
		}
		if err := s.SetRecordingTaskID(rec.ID, id); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(`UPDATE recordings SET task_id = COALESCE(
		(SELECT h.id FROM queue_history h WHERE h.queue = 'recording' AND h.recording_id = recordings.id ORDER BY h.id ASC LIMIT 1), 0)
		WHERE task_id = 0`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE queue_history SET task_id = COALESCE(
		(SELECT r.task_id FROM recordings r WHERE r.id = queue_history.recording_id), 0)
		WHERE queue <> 'recording' AND task_id = 0 AND recording_id > 0`); err != nil {
		return err
	}
	recordings, err = s.queryRecordings(`SELECT ` + recordingColumns + ` FROM recordings r
		WHERE r.status IN ('sent', 'failed', 'skipped') AND r.task_id > 0
			AND NOT EXISTS (SELECT 1 FROM queue_history h WHERE h.queue = 'send' AND h.recording_id = r.id)
		ORDER BY r.id ASC`)
	if err != nil {
		return err
	}
	for _, rec := range recordings {
		finishedAt := rec.UploadedAt
		if finishedAt == 0 {
			finishedAt = rec.CreatedAt
		}
		if _, err := s.CreateQueueTask(QueueHistory{
			Queue:       "send",
			TaskID:      rec.TaskID,
			RecordingID: rec.ID,
			FileName:    rec.FileName,
			HostName:    rec.HostName,
			RoomName:    rec.RoomName,
			TargetURL:   rec.TargetURL,
			Status:      rec.Status,
			Message:     rec.Error,
			FileSize:    rec.FileSize,
			CreatedAt:   rec.CreatedAt,
			FinishedAt:  finishedAt,
		}); err != nil {
			return err
		}
	}
	return s.backfillTaskCodes()
}

func (s *Store) backfillTaskCodes() error {
	rows, err := s.db.Query(`SELECT id FROM queue_history WHERE queue = 'recording' AND task_code = '' ORDER BY id ASC`)
	if err != nil {
		return err
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, id := range ids {
		assigned := false
		for attempt := 0; attempt < 20; attempt++ {
			code, err := generateTaskCode()
			if err != nil {
				return err
			}
			_, err = s.db.Exec(`UPDATE queue_history SET task_code = ? WHERE id = ?`, code, id)
			if err == nil {
				assigned = true
				break
			}
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				continue
			}
			return err
		}
		if !assigned {
			return errors.New("生成任务编号失败")
		}
	}
	_, err = s.db.Exec(`UPDATE queue_history SET task_code = COALESCE(
		(SELECT r.task_code FROM queue_history r WHERE r.id = queue_history.task_id), '')
		WHERE queue <> 'recording' AND task_code = '' AND task_id > 0`)
	return err
}

// CleanupQueueHistory 清理超过指定天数的已完成队列任务.
func (s *Store) CleanupQueueHistory(days int, now time.Time) error {
	if days < 1 {
		days = 7
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour).Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM queue_history
		WHERE queue IN ('convert', 'send') AND finished_at > 0 AND finished_at < ?
			AND status IN ('completed', 'sent', 'failed', 'skipped')`, cutoff); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM queue_history
		WHERE queue = 'recording' AND finished_at > 0 AND finished_at < ?
			AND status IN ('completed', 'failed', 'interrupted')
			AND NOT EXISTS (SELECT 1 FROM queue_history c WHERE c.task_id = queue_history.id)`, cutoff); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM recordings
		WHERE status IN ('sent', 'failed', 'skipped')
			AND (CASE WHEN uploaded_at > 0 THEN uploaded_at ELSE created_at END) < ?`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}

const telegramAccountColumns = `id, name, mode, api_id, api_hash, bot_token, phone, authorized, account, user_id, premium, created_at, updated_at`

func scanTelegramAccount(scanner interface{ Scan(...any) error }) (TelegramAccount, error) {
	var acc TelegramAccount
	var authorized, premium int
	err := scanner.Scan(
		&acc.ID, &acc.Name, &acc.Mode, &acc.APIID, &acc.APIHash, &acc.BotToken, &acc.Phone,
		&authorized, &acc.Account, &acc.UserID, &premium, &acc.CreatedAt, &acc.UpdatedAt,
	)
	if err != nil {
		return TelegramAccount{}, err
	}
	acc.Authorized = authorized != 0
	acc.Premium = premium != 0
	return acc, nil
}

// ListTelegramAccounts 返回全部 Telegram 账号.
func (s *Store) ListTelegramAccounts() ([]TelegramAccount, error) {
	rows, err := s.db.Query(`SELECT ` + telegramAccountColumns + ` FROM telegram_accounts ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := make([]TelegramAccount, 0)
	for rows.Next() {
		acc, err := scanTelegramAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, acc)
	}
	return accounts, rows.Err()
}

// GetTelegramAccount 按 ID 查询 Telegram 账号.
func (s *Store) GetTelegramAccount(id int64) (TelegramAccount, error) {
	return scanTelegramAccount(s.db.QueryRow(`SELECT `+telegramAccountColumns+` FROM telegram_accounts WHERE id = ?`, id))
}

// AddTelegramAccount 新增 Telegram 账号.
func (s *Store) AddTelegramAccount(acc TelegramAccount) (TelegramAccount, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO telegram_accounts (name, mode, api_id, api_hash, bot_token, phone, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		acc.Name, acc.Mode, acc.APIID, acc.APIHash, acc.BotToken, acc.Phone, now, now)
	if err != nil {
		return TelegramAccount{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TelegramAccount{}, err
	}
	acc.ID = id
	acc.CreatedAt = now
	acc.UpdatedAt = now
	return acc, nil
}

// UpdateTelegramAccount 更新 Telegram 账号.
func (s *Store) UpdateTelegramAccount(acc TelegramAccount) (TelegramAccount, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(`UPDATE telegram_accounts SET name = ?, mode = ?, api_id = ?, api_hash = ?, bot_token = ?, phone = ?, updated_at = ? WHERE id = ?`,
		acc.Name, acc.Mode, acc.APIID, acc.APIHash, acc.BotToken, acc.Phone, now, acc.ID)
	if err != nil {
		return TelegramAccount{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return TelegramAccount{}, err
	}
	if affected == 0 {
		return TelegramAccount{}, sql.ErrNoRows
	}
	return s.GetTelegramAccount(acc.ID)
}

// UpdateTelegramAccountStatus 更新 Telegram 账号持久化的登录状态.
func (s *Store) UpdateTelegramAccountStatus(id int64, authorized bool, account string, userID int64, premium bool) error {
	_, err := s.db.Exec(`UPDATE telegram_accounts SET authorized = ?, account = ?, user_id = ?, premium = ? WHERE id = ?`,
		boolInt(authorized), account, userID, boolInt(premium), id)
	return err
}

// DeleteTelegramAccount 删除 Telegram 账号及其发送目标和会话.
func (s *Store) DeleteTelegramAccount(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM telegram_accounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	if _, err := tx.Exec(`DELETE FROM telegram_targets WHERE account_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM telegram_sessions WHERE account_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE targets SET telegram_account_id = 0, telegram_target_id = 0 WHERE telegram_account_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE recordings SET status = 'failed', error = ?
		WHERE telegram_account_id = ? AND status IN ('pending', 'converting', 'ready', 'uploading', 'paused')`,
		ErrTelegramAccountDeleted.Error(), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE queue_history SET status = 'failed', message = ?, finished_at = ?
		WHERE finished_at = 0 AND queue IN ('convert', 'send')
			AND recording_id IN (
				SELECT id FROM recordings WHERE telegram_account_id = ? AND status = 'failed' AND error = ?
			)`,
		ErrTelegramAccountDeleted.Error(), time.Now().Unix(), id, ErrTelegramAccountDeleted.Error()); err != nil {
		return err
	}
	return tx.Commit()
}

// ListTelegramTargets 返回全部 Telegram 发送目标.
func (s *Store) ListTelegramTargets() ([]TelegramTarget, error) {
	rows, err := s.db.Query(`SELECT id, account_id, chat_id, title, created_at FROM telegram_targets ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := make([]TelegramTarget, 0)
	for rows.Next() {
		var target TelegramTarget
		if err := rows.Scan(&target.ID, &target.AccountID, &target.ChatID, &target.Title, &target.CreatedAt); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

// GetTelegramTarget 按 ID 查询 Telegram 发送目标.
func (s *Store) GetTelegramTarget(id int64) (TelegramTarget, error) {
	var target TelegramTarget
	err := s.db.QueryRow(`SELECT id, account_id, chat_id, title, created_at FROM telegram_targets WHERE id = ?`, id).
		Scan(&target.ID, &target.AccountID, &target.ChatID, &target.Title, &target.CreatedAt)
	return target, err
}

// AddTelegramTarget 为账号新增发送目标.
func (s *Store) AddTelegramTarget(accountID int64, chatID, title string) (TelegramTarget, error) {
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO telegram_targets (account_id, chat_id, title, created_at) VALUES (?, ?, ?, ?)`, accountID, chatID, title, now)
	if err != nil {
		return TelegramTarget{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return TelegramTarget{}, err
	}
	return TelegramTarget{ID: id, AccountID: accountID, ChatID: chatID, Title: title, CreatedAt: now}, nil
}

// SetTelegramTargetTitle 更新发送目标的频道/群组名称.
func (s *Store) SetTelegramTargetTitle(id int64, title string) error {
	_, err := s.db.Exec(`UPDATE telegram_targets SET title = ? WHERE id = ?`, title, id)
	return err
}

// DeleteTelegramTarget 删除发送目标并清除监听目标上的关联.
func (s *Store) DeleteTelegramTarget(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM telegram_targets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	if _, err := tx.Exec(`UPDATE targets SET telegram_account_id = 0, telegram_target_id = 0 WHERE telegram_target_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadTelegramSession 读取匹配指纹的 Telegram 会话数据.
func (s *Store) LoadTelegramSession(accountID int64, fingerprint string) ([]byte, bool, error) {
	var storedFingerprint string
	var data []byte
	err := s.db.QueryRow(`SELECT fingerprint, session FROM telegram_sessions WHERE account_id = ?`, accountID).Scan(&storedFingerprint, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if storedFingerprint != fingerprint {
		return nil, false, nil
	}
	return data, true, nil
}

// SaveTelegramSession 保存 Telegram 会话数据.
func (s *Store) SaveTelegramSession(accountID int64, fingerprint string, data []byte) error {
	_, err := s.db.Exec(`INSERT INTO telegram_sessions (account_id, fingerprint, session, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET fingerprint = excluded.fingerprint, session = excluded.session, updated_at = excluded.updated_at`,
		accountID, fingerprint, data, time.Now().Unix())
	return err
}

// ClearTelegramSession 清除指定账号的 Telegram 会话.
func (s *Store) ClearTelegramSession(accountID int64) error {
	_, err := s.db.Exec(`DELETE FROM telegram_sessions WHERE account_id = ?`, accountID)
	return err
}

// GetAuth 读取本地管理员登录凭据.
func (s *Store) GetAuth() (Auth, error) {
	var auth Auth
	err := s.db.QueryRow(`SELECT username, password_hash, session_secret FROM admin_auth WHERE id = 1`).
		Scan(&auth.Username, &auth.PasswordHash, &auth.SessionSecret)
	return auth, err
}

// CreateAuth 保存首次启动生成的管理员登录凭据.
func (s *Store) CreateAuth(auth Auth) error {
	_, err := s.db.Exec(`INSERT INTO admin_auth (id, username, password_hash, session_secret, created_at) VALUES (1, ?, ?, ?, ?)`,
		auth.Username, auth.PasswordHash, auth.SessionSecret, time.Now().Unix())
	return err
}

// GetSettings 读取应用设置.
func (s *Store) GetSettings() (Settings, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings WHERE key IN ('max_recording_concurrency', 'max_convert_concurrency', 'max_send_concurrency', 'queue_cleanup_days', 'premium_4gb_upload', 'single_file_size_percent', 'monitor_interval_seconds', 'send_target_display_mode', 'ffmpeg_path', 'convert_failure_action', 'auto_delete_original_after_convert', 'auto_delete_converted_after_send', 'auto_delete_original_after_send', 'filename_template', 'description_template', 'custom_variables')`)
	if err != nil {
		return Settings{}, err
	}
	defer rows.Close()
	settings := Settings{
		MaxRecordingConcurrency: 0,
		MaxConvertConcurrency:   1,
		MaxSendConcurrency:      0,
		QueueCleanupDays:        7,
		Premium4GBUpload:        true,
		SingleFileSizePercent:   DefaultSingleFileSizePercent,
		MonitorIntervalSeconds:  30,
		SendTargetDisplayMode:   "name",
		ConvertFailureAction:    ConvertFailureSendOriginal,
		FilenameTemplate:        templating.DefaultFilenameTemplate,
		DescriptionTemplate:     templating.DefaultDescriptionTemplate,
		CustomVariables:         []CustomVariable{},
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return Settings{}, err
		}
		switch key {
		case "max_recording_concurrency":
			if n, err := strconv.Atoi(value); err == nil && n >= 0 {
				settings.MaxRecordingConcurrency = n
			}
		case "max_convert_concurrency":
			if n, err := strconv.Atoi(value); err == nil && n >= 0 {
				settings.MaxConvertConcurrency = n
			}
		case "max_send_concurrency":
			if n, err := strconv.Atoi(value); err == nil && n >= 0 {
				settings.MaxSendConcurrency = n
			}
		case "queue_cleanup_days":
			if n, err := strconv.Atoi(value); err == nil && n >= 1 {
				settings.QueueCleanupDays = n
			}
		case "premium_4gb_upload":
			settings.Premium4GBUpload = value == "1"
		case "single_file_size_percent":
			if n, err := strconv.Atoi(value); err == nil && n >= MinSingleFileSizePercent && n <= MaxSingleFileSizePercent {
				settings.SingleFileSizePercent = n
			}
		case "monitor_interval_seconds":
			if n, err := strconv.Atoi(value); err == nil && n >= 1 {
				settings.MonitorIntervalSeconds = n
			}
		case "send_target_display_mode":
			if value == "id" {
				settings.SendTargetDisplayMode = "id"
			} else {
				settings.SendTargetDisplayMode = "name"
			}
		case "ffmpeg_path":
			settings.FFmpegPath = value
		case "convert_failure_action":
			settings.ConvertFailureAction = NormalizeConvertFailureAction(value)
		case "auto_delete_original_after_convert":
			settings.AutoDeleteOriginalAfterConvert = value == "1"
		case "auto_delete_converted_after_send":
			settings.AutoDeleteConvertedAfterSend = value == "1"
		case "auto_delete_original_after_send":
			settings.AutoDeleteOriginalAfterSend = value == "1"
		case "filename_template":
			settings.FilenameTemplate = value
		case "description_template":
			settings.DescriptionTemplate = value
		case "custom_variables":
			if strings.TrimSpace(value) != "" {
				if err := json.Unmarshal([]byte(value), &settings.CustomVariables); err != nil {
					return Settings{}, fmt.Errorf("解析自定义变量失败: %w", err)
				}
			}
		}
	}
	if strings.TrimSpace(settings.FilenameTemplate) == "" {
		settings.FilenameTemplate = templating.DefaultFilenameTemplate
	}
	if settings.CustomVariables == nil {
		settings.CustomVariables = []CustomVariable{}
	}
	if settings.AutoDeleteOriginalAfterConvert {
		settings.AutoDeleteOriginalAfterSend = false
	}
	return settings, rows.Err()
}

// SaveSettings 保存应用设置.
func (s *Store) SaveSettings(settings Settings) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	recordingConcurrency := settings.MaxRecordingConcurrency
	if recordingConcurrency < 0 {
		recordingConcurrency = 0
	}
	convertConcurrency := settings.MaxConvertConcurrency
	if convertConcurrency < 0 {
		convertConcurrency = 1
	}
	sendConcurrency := settings.MaxSendConcurrency
	if sendConcurrency < 0 {
		sendConcurrency = 0
	}
	cleanupDays := settings.QueueCleanupDays
	if cleanupDays < 1 {
		cleanupDays = 7
	}
	singleFileSizePercent := normalizedSingleFileSizePercent(settings.SingleFileSizePercent)
	monitorInterval := settings.MonitorIntervalSeconds
	if monitorInterval < 1 {
		monitorInterval = 30
	}
	targetDisplayMode := settings.SendTargetDisplayMode
	if targetDisplayMode != "id" {
		targetDisplayMode = "name"
	}
	autoDeleteOriginalAfterSend := settings.AutoDeleteOriginalAfterSend
	if settings.AutoDeleteOriginalAfterConvert {
		autoDeleteOriginalAfterSend = false
	}
	filenameTemplate := strings.TrimSpace(settings.FilenameTemplate)
	if filenameTemplate == "" {
		filenameTemplate = templating.DefaultFilenameTemplate
	}
	descriptionTemplate := settings.DescriptionTemplate
	customVariables := settings.CustomVariables
	if customVariables == nil {
		customVariables = []CustomVariable{}
	}
	customVariablesJSON, err := json.Marshal(customVariables)
	if err != nil {
		return err
	}
	const upsert = `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := tx.Exec(upsert, "max_recording_concurrency", strconv.Itoa(recordingConcurrency)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "max_convert_concurrency", strconv.Itoa(convertConcurrency)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "max_send_concurrency", strconv.Itoa(sendConcurrency)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "queue_cleanup_days", strconv.Itoa(cleanupDays)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "premium_4gb_upload", boolString(settings.Premium4GBUpload)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "single_file_size_percent", strconv.Itoa(singleFileSizePercent)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "monitor_interval_seconds", strconv.Itoa(monitorInterval)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "send_target_display_mode", targetDisplayMode); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "ffmpeg_path", settings.FFmpegPath); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "convert_failure_action", NormalizeConvertFailureAction(settings.ConvertFailureAction)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "auto_delete_original_after_convert", boolString(settings.AutoDeleteOriginalAfterConvert)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "auto_delete_converted_after_send", boolString(settings.AutoDeleteConvertedAfterSend)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "auto_delete_original_after_send", boolString(autoDeleteOriginalAfterSend)); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "filename_template", filenameTemplate); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "description_template", descriptionTemplate); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "custom_variables", string(customVariablesJSON)); err != nil {
		return err
	}
	return tx.Commit()
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
