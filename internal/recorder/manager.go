package recorder

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Yeqingky/RecGram/internal/stream"
	"github.com/Yeqingky/RecGram/internal/templating"
)

var (
	// ErrTargetExists 表示监听目标已存在.
	ErrTargetExists = errors.New("监听目标已存在")
	// ErrTargetNotFound 表示监听目标不存在.
	ErrTargetNotFound = errors.New("监听目标不存在")
)

// RecordingFile 表示录制产出文件.
type RecordingFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// RecordingEvent 表示一次录制结束事件.
type RecordingEvent struct {
	URL         string          `json:"url"`
	LiveID      string          `json:"live_id"`
	Platform    string          `json:"platform"`
	HostName    string          `json:"host_name"`
	RoomName    string          `json:"room_name"`
	Status      string          `json:"status"`
	Error       string          `json:"error,omitempty"`
	Files       []RecordingFile `json:"files"`
	CompletedAt time.Time       `json:"completed_at"`
}

// RoomStatus 表示监听目标当前运行状态.
type RoomStatus struct {
	URL                string `json:"url"`
	LiveID             string `json:"live_id"`
	Platform           string `json:"platform"`
	HostName           string `json:"host_name"`
	RoomName           string `json:"room_name"`
	Status             bool   `json:"status"`
	Listening          bool   `json:"listening"`
	Recording          bool   `json:"recording"`
	RecordingPreparing bool   `json:"recording_preparing"`
	RecordingQueued    bool   `json:"recording_queued"`
	RecordingSize      int64  `json:"recording_size,omitempty"`
	FileName           string `json:"file_name,omitempty"`
	Initializing       bool   `json:"initializing"`
	LastError          string `json:"last_error,omitempty"`
	LastStartTime      int64  `json:"last_start_time,omitempty"`
}

// Options 是录制管理器配置.
type Options struct {
	OutputDir        string
	Interval         time.Duration
	OnRecord         func(RecordingEvent)
	OnChange         func()
	NewLive          LiveFactory
	FilenameTemplate string
	TargetVariables  func(url string) map[string]string
}

// Manager 管理监听目标及其录制循环.
type Manager struct {
	outputDir     string
	interval      time.Duration
	partSizeLimit int64
	onRecord      func(RecordingEvent)
	onChange      func()
	newLive       LiveFactory
	ctx           context.Context
	cancel        context.CancelFunc

	templateMu       sync.RWMutex
	filenameTemplate string
	targetVariables  func(url string) map[string]string

	mu      sync.Mutex
	runners map[string]*runner
	wg      sync.WaitGroup

	queueMu          sync.Mutex
	maxRecordings    int
	activeRecordings map[string]bool
	queuedRecordings []string
	queuedSet        map[string]bool
}

// NewManager 创建录制管理器.
func NewManager(opts Options) (*Manager, error) {
	if strings.TrimSpace(opts.OutputDir) == "" {
		return nil, errors.New("录制输出目录不能为空")
	}
	if opts.NewLive == nil {
		return nil, errors.New("未配置直播平台解析器")
	}
	outputDir, err := filepath.Abs(opts.OutputDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, err
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	filenameTemplate := opts.FilenameTemplate
	if strings.TrimSpace(filenameTemplate) == "" {
		filenameTemplate = templating.DefaultFilenameTemplate
	}
	return &Manager{
		outputDir:        outputDir,
		interval:         interval,
		onRecord:         opts.OnRecord,
		onChange:         opts.OnChange,
		newLive:          opts.NewLive,
		filenameTemplate: filenameTemplate,
		targetVariables:  opts.TargetVariables,
		ctx:              ctx,
		cancel:           cancel,
		runners:          make(map[string]*runner),
		activeRecordings: make(map[string]bool),
		queuedSet:        make(map[string]bool),
	}, nil
}

// SetFilenameTemplate 更新录制文件名模板.
func (m *Manager) SetFilenameTemplate(template string) {
	if strings.TrimSpace(template) == "" {
		template = templating.DefaultFilenameTemplate
	}
	m.templateMu.Lock()
	m.filenameTemplate = template
	m.templateMu.Unlock()
}

func (m *Manager) currentFilenameTemplate() string {
	m.templateMu.RLock()
	defer m.templateMu.RUnlock()
	return m.filenameTemplate
}

func (m *Manager) targetVariableValues(url string) map[string]string {
	m.templateMu.RLock()
	fn := m.targetVariables
	m.templateMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(url)
}

// SetOnRecord 设置录制结束回调.
func (m *Manager) SetOnRecord(fn func(RecordingEvent)) {
	m.mu.Lock()
	m.onRecord = fn
	m.mu.Unlock()
}

func (m *Manager) notifyChange() {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// SetDefaultInterval 设置新监听目标的默认检测间隔.
func (m *Manager) SetDefaultInterval(interval time.Duration) {
	if interval <= 0 {
		return
	}
	m.mu.Lock()
	m.interval = interval
	m.mu.Unlock()
}

// SetTargetInterval 更新指定监听目标的检测间隔.
func (m *Manager) SetTargetInterval(rawURL string, interval time.Duration) {
	if interval <= 0 {
		return
	}
	urlStr, err := NormalizeURL(rawURL)
	if err != nil {
		return
	}
	m.mu.Lock()
	r := m.runners[urlStr]
	m.mu.Unlock()
	if r != nil {
		r.setInterval(interval)
	}
}

// SetMaxRecordings 设置同时录制的最大并发数, 0 表示不限制.
func (m *Manager) SetMaxRecordings(limit int) {
	if limit < 0 {
		limit = 0
	}
	m.queueMu.Lock()
	m.maxRecordings = limit
	m.queueMu.Unlock()
	m.wakeQueued()
}

// SetPartSizeLimit 设置录制分片大小上限.
func (m *Manager) SetPartSizeLimit(limit int64) {
	if limit <= 0 {
		return
	}
	m.mu.Lock()
	m.partSizeLimit = limit
	m.mu.Unlock()
}

func (m *Manager) currentPartSizeLimit() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.partSizeLimit
}

// QueuedRecordingURLs 返回按顺序排队等待录制槽位的直播间地址.
func (m *Manager) QueuedRecordingURLs() []string {
	m.queueMu.Lock()
	defer m.queueMu.Unlock()
	return append([]string(nil), m.queuedRecordings...)
}

func (m *Manager) acquireRecording(urlStr string) bool {
	m.queueMu.Lock()
	if m.activeRecordings[urlStr] {
		m.queueMu.Unlock()
		return true
	}
	if m.queuedSet[urlStr] && (len(m.queuedRecordings) == 0 || m.queuedRecordings[0] != urlStr) {
		m.queueMu.Unlock()
		return false
	}
	if m.maxRecordings > 0 && len(m.activeRecordings) >= m.maxRecordings {
		if !m.queuedSet[urlStr] {
			m.queuedRecordings = append(m.queuedRecordings, urlStr)
			m.queuedSet[urlStr] = true
		}
		m.queueMu.Unlock()
		return false
	}
	if m.queuedSet[urlStr] {
		m.removeQueuedLocked(urlStr)
	}
	m.activeRecordings[urlStr] = true
	m.queueMu.Unlock()
	m.wakeQueued()
	return true
}

func (m *Manager) releaseRecording(urlStr string) {
	m.queueMu.Lock()
	delete(m.activeRecordings, urlStr)
	m.queueMu.Unlock()
	m.wakeQueued()
}

func (m *Manager) cancelQueuedRecording(urlStr string) {
	m.queueMu.Lock()
	if !m.queuedSet[urlStr] {
		m.queueMu.Unlock()
		return
	}
	m.removeQueuedLocked(urlStr)
	m.queueMu.Unlock()
	m.wakeQueued()
}

func (m *Manager) removeQueuedLocked(urlStr string) {
	delete(m.queuedSet, urlStr)
	for index, queuedURL := range m.queuedRecordings {
		if queuedURL != urlStr {
			continue
		}
		m.queuedRecordings = append(m.queuedRecordings[:index], m.queuedRecordings[index+1:]...)
		break
	}
}

func (m *Manager) wakeQueued() {
	m.queueMu.Lock()
	limit := m.maxRecordings
	available := len(m.queuedRecordings)
	if limit > 0 {
		available = limit - len(m.activeRecordings)
		if available <= 0 {
			m.queueMu.Unlock()
			return
		}
		if available > len(m.queuedRecordings) {
			available = len(m.queuedRecordings)
		}
	}
	urls := append([]string(nil), m.queuedRecordings[:available]...)
	m.queueMu.Unlock()
	for _, urlStr := range urls {
		m.mu.Lock()
		r := m.runners[urlStr]
		m.mu.Unlock()
		if r != nil {
			r.wakeUp()
		}
	}
}

// NormalizeURL 规范化直播地址.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("直播间地址不能为空")
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("直播间地址无效: %w", err)
	}
	if u.Host == "" {
		return "", errors.New("直播间地址缺少主机名")
	}
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		return "", errors.New("直播间地址缺少房间号")
	}
	return u.String(), nil
}

// AddTarget 添加监听目标.
func (m *Manager) AddTarget(rawURL string, enabled bool, interval time.Duration) (RoomStatus, error) {
	urlStr, err := NormalizeURL(rawURL)
	if err != nil {
		return RoomStatus{}, err
	}
	liveObj, err := m.newLive(urlStr)
	if err != nil {
		return RoomStatus{}, err
	}
	m.mu.Lock()
	if _, exists := m.runners[urlStr]; exists {
		m.mu.Unlock()
		return RoomStatus{}, ErrTargetExists
	}
	if interval <= 0 {
		interval = m.interval
	}
	r := newRunner(m, m.ctx, urlStr, liveObj, enabled, interval, m.outputDir, m.onRecord)
	m.runners[urlStr] = r
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		r.run()
	}()
	m.notifyChange()
	return r.status(), nil
}

// RemoveTarget 删除监听目标并停止录制.
func (m *Manager) RemoveTarget(rawURL string) error {
	urlStr, err := NormalizeURL(rawURL)
	if err != nil {
		return err
	}
	m.mu.Lock()
	r := m.runners[urlStr]
	if r == nil {
		m.mu.Unlock()
		return ErrTargetNotFound
	}
	delete(m.runners, urlStr)
	m.mu.Unlock()
	r.stop()
	m.notifyChange()
	return nil
}

// SetEnabled 开启或关闭监听目标.
func (m *Manager) SetEnabled(rawURL string, enabled bool) (RoomStatus, error) {
	urlStr, err := NormalizeURL(rawURL)
	if err != nil {
		return RoomStatus{}, err
	}
	m.mu.Lock()
	r := m.runners[urlStr]
	m.mu.Unlock()
	if r == nil {
		return RoomStatus{}, ErrTargetNotFound
	}
	r.setEnabled(enabled)
	return r.status(), nil
}

// Rooms 返回全部监听目标状态.
func (m *Manager) Rooms() []RoomStatus {
	m.mu.Lock()
	runners := make([]*runner, 0, len(m.runners))
	for _, r := range m.runners {
		runners = append(runners, r)
	}
	m.mu.Unlock()
	statuses := make([]RoomStatus, 0, len(runners))
	for _, r := range runners {
		statuses = append(statuses, r.status())
	}
	sort.Slice(statuses, func(i, j int) bool {
		return statuses[i].URL < statuses[j].URL
	})
	return statuses
}

// Room 返回单个监听目标状态.
func (m *Manager) Room(rawURL string) (RoomStatus, bool) {
	urlStr, err := NormalizeURL(rawURL)
	if err != nil {
		return RoomStatus{}, false
	}
	m.mu.Lock()
	r := m.runners[urlStr]
	m.mu.Unlock()
	if r == nil {
		return RoomStatus{}, false
	}
	return r.status(), true
}

// Close 停止全部监听与录制.
func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	runners := make([]*runner, 0, len(m.runners))
	for _, r := range m.runners {
		runners = append(runners, r)
	}
	m.runners = make(map[string]*runner)
	m.mu.Unlock()
	for _, r := range runners {
		r.stop()
	}
	m.wg.Wait()
}

type runner struct {
	manager  *Manager
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	url      string
	live     Live
	platform string
	liveID   string
	interval time.Duration
	output   string
	wake     chan struct{}

	mu          sync.RWMutex
	enabled     bool
	initialized bool
	hostName    string
	roomName    string
	living      bool
	lastError   string
	recording   bool
	preparing   bool
	queued      bool
	fileName    string
	recordPaths []string
	lastStart   time.Time
	recCancel   context.CancelFunc
	recDone     chan struct{}
	onRecord    func(RecordingEvent)
}

func newRunner(manager *Manager, parent context.Context, rawURL string, live Live, enabled bool, interval time.Duration, output string, onRecord func(RecordingEvent)) *runner {
	ctx, cancel := context.WithCancel(parent)
	sum := md5.Sum([]byte(rawURL))
	return &runner{
		manager:  manager,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		url:      rawURL,
		live:     live,
		platform: live.PlatformName(),
		liveID:   hex.EncodeToString(sum[:]),
		interval: interval,
		output:   output,
		wake:     make(chan struct{}, 1),
		enabled:  enabled,
		onRecord: onRecord,
	}
}

func (r *runner) run() {
	defer close(r.done)
	defer r.manager.cancelQueuedRecording(r.url)
	for {
		if r.ctx.Err() != nil {
			r.stopRecording()
			return
		}
		if !r.isEnabled() {
			r.stopRecording()
			r.manager.cancelQueuedRecording(r.url)
			r.mu.Lock()
			r.preparing = false
			r.recording = false
			r.queued = false
			r.mu.Unlock()
			r.manager.notifyChange()
			select {
			case <-r.ctx.Done():
				return
			case <-r.wake:
			}
			continue
		}
		r.pollOnce()
		select {
		case <-r.ctx.Done():
			r.stopRecording()
			return
		case <-r.wake:
			continue
		case <-time.After(r.getInterval()):
		}
	}
}

func (r *runner) getInterval() time.Duration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.interval
}

func (r *runner) setInterval(interval time.Duration) {
	r.mu.Lock()
	r.interval = interval
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runner) setQueued(queued bool) {
	r.mu.Lock()
	r.queued = queued
	r.mu.Unlock()
}

func (r *runner) wakeUp() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runner) pollOnce() {
	defer r.manager.notifyChange()
	reqCtx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	info, err := r.live.GetInfo(reqCtx)
	cancel()
	if r.ctx.Err() != nil {
		return
	}
	if err != nil {
		r.mu.Lock()
		r.lastError = err.Error()
		r.mu.Unlock()
		return
	}
	r.mu.Lock()
	r.initialized = true
	r.hostName = info.HostName
	r.roomName = info.RoomName
	r.living = info.Living
	r.lastError = ""
	recordingActive := r.recCancel != nil
	r.mu.Unlock()

	if info.Living {
		if !recordingActive {
			if r.manager.acquireRecording(r.url) {
				r.setQueued(false)
				r.startRecording()
			} else {
				r.setQueued(true)
			}
		} else {
			r.setQueued(false)
		}
		return
	}
	r.manager.cancelQueuedRecording(r.url)
	r.setQueued(false)
	if recordingActive {
		r.stopRecording()
	}
}

func (r *runner) startRecording() {
	r.mu.Lock()
	if r.recCancel != nil {
		r.mu.Unlock()
		return
	}
	recCtx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	r.recCancel = cancel
	r.recDone = done
	r.preparing = true
	r.recording = false
	hostName := r.hostName
	roomName := r.roomName
	r.mu.Unlock()
	r.manager.notifyChange()
	go r.recordLoop(recCtx, done, hostName, roomName)
}

func (r *runner) recordLoop(recCtx context.Context, done chan struct{}, hostName, roomName string) {
	defer close(done)
	var finalErr error
	defer func() {
		r.mu.Lock()
		r.recCancel = nil
		r.recDone = nil
		r.preparing = false
		r.recording = false
		r.fileName = ""
		r.recordPaths = nil
		if finalErr != nil && r.ctx.Err() == nil {
			r.lastError = finalErr.Error()
		}
		r.mu.Unlock()
		r.manager.notifyChange()
		r.manager.releaseRecording(r.url)
	}()

	fetchCtx, cancel := context.WithTimeout(recCtx, 20*time.Second)
	streams, err := r.live.GetStreamInfos(fetchCtx)
	cancel()
	if err != nil {
		if recCtx.Err() == nil {
			finalErr = err
		}
		return
	}
	selected := pickStream(streams)
	if selected == nil {
		finalErr = errors.New("未找到可用的直播流")
		return
	}
	basePath, err := buildOutputBase(r.output, r.platform, hostName, roomName, time.Now(),
		r.manager.currentFilenameTemplate(), r.manager.targetVariableValues(r.url))
	if err != nil {
		finalErr = err
		return
	}
	partSizeLimit := r.manager.currentPartSizeLimit()
	if partSizeLimit <= 0 {
		finalErr = errors.New("未配置分片大小上限")
		return
	}
	r.mu.Lock()
	r.preparing = false
	r.recording = true
	r.recordPaths = nil
	r.lastStart = time.Now()
	r.mu.Unlock()
	r.manager.notifyChange()

	source := stream.Source{
		URL:     selected.URL,
		Format:  selected.Format,
		Headers: selected.Headers,
	}
	paths, err := stream.RecordWithStart(recCtx, source, basePath, partSizeLimit, func(outputPath string) {
		r.mu.Lock()
		r.fileName = filepath.Base(outputPath)
		r.recordPaths = append(r.recordPaths, outputPath)
		r.mu.Unlock()
		r.manager.notifyChange()
	})
	if recCtx.Err() != nil {
		err = nil
	}
	if err != nil {
		finalErr = err
	}
	r.finalizeRecording(paths, hostName, roomName, finalErr)
}

func (r *runner) finalizeRecording(paths []string, hostName, roomName string, recordErr error) {
	files := make([]RecordingFile, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() == 0 {
			_ = os.Remove(path)
			continue
		}
		files = append(files, RecordingFile{Path: path, Size: info.Size()})
	}
	if len(files) == 0 {
		if recordErr == nil {
			return
		}
		callback := r.onRecord
		if callback == nil {
			return
		}
		callback(RecordingEvent{
			URL:         r.url,
			LiveID:      r.liveID,
			Platform:    r.platform,
			HostName:    hostName,
			RoomName:    roomName,
			Status:      "failed",
			Error:       recordErr.Error(),
			CompletedAt: time.Now(),
		})
		return
	}
	callback := r.onRecord
	if callback == nil {
		return
	}
	status := "completed"
	errMessage := ""
	if recordErr != nil {
		status = "failed"
		errMessage = recordErr.Error()
	}
	callback(RecordingEvent{
		URL:         r.url,
		LiveID:      r.liveID,
		Platform:    r.platform,
		HostName:    hostName,
		RoomName:    roomName,
		Status:      status,
		Error:       errMessage,
		Files:       files,
		CompletedAt: time.Now(),
	})
}

func (r *runner) stopRecording() {
	r.mu.RLock()
	cancel := r.recCancel
	done := r.recDone
	r.mu.RUnlock()
	if cancel == nil {
		return
	}
	cancel()
	if done != nil {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	}
}

func (r *runner) stop() {
	r.cancel()
	<-r.done
}

func (r *runner) isEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

func (r *runner) setEnabled(enabled bool) {
	r.mu.Lock()
	r.enabled = enabled
	r.mu.Unlock()
	r.manager.notifyChange()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *runner) status() RoomStatus {
	r.mu.RLock()
	initializing := r.enabled && !r.initialized
	hostName := r.hostName
	roomName := r.roomName
	paths := append([]string(nil), r.recordPaths...)
	status := RoomStatus{
		URL:                r.url,
		LiveID:             r.liveID,
		Platform:           r.platform,
		HostName:           hostName,
		RoomName:           roomName,
		Status:             r.living,
		Listening:          r.enabled,
		Recording:          r.recording,
		RecordingPreparing: r.preparing,
		RecordingQueued:    r.queued,
		FileName:           r.fileName,
		Initializing:       initializing,
		LastError:          r.lastError,
	}
	if !r.lastStart.IsZero() {
		status.LastStartTime = r.lastStart.Unix()
	}
	r.mu.RUnlock()
	if hostName == "" {
		switch {
		case initializing:
			hostName = "初始化中..."
		case status.Listening:
			hostName = "获取失败"
		}
		status.HostName = hostName
	}
	if roomName == "" {
		status.RoomName = r.url
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			status.RecordingSize += info.Size()
		}
	}
	return status
}

func pickStream(streams []*StreamInfo) *StreamInfo {
	valid := make([]*StreamInfo, 0, len(streams))
	for _, item := range streams {
		if item == nil || item.URL == nil {
			continue
		}
		scheme := strings.ToLower(item.URL.Scheme)
		if (scheme != "http" && scheme != "https") || item.URL.Host == "" {
			continue
		}
		valid = append(valid, item)
	}
	if len(valid) == 0 {
		return nil
	}
	for _, item := range valid {
		if stream.NormalizeFormat(item.Format, item.URL) == "flv" {
			return item
		}
	}
	return valid[0]
}

func buildOutputBase(outputDir, platform, hostName, roomName string, now time.Time, filenameTemplate string, customVariables map[string]string) (string, error) {
	host := sanitizeFilename(hostName)
	if host == "" {
		host = "未知主播"
	}
	platformDir := sanitizeFilename(platform)
	if platformDir == "" {
		platformDir = "其他"
	}
	dir := filepath.Join(outputDir, platformDir, host)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	values := templating.FilenameVariables(now, platform, hostName, roomName, customVariables)
	base := sanitizeFilename(templating.Render(filenameTemplate, values))
	if base == "" || base == "." || base == ".." {
		base = sanitizeFilename(templating.Render(templating.DefaultFilenameTemplate, values))
	}
	if base == "" || base == "." || base == ".." {
		base = "unknown"
	}
	path := filepath.Join(dir, base)
	for index := 1; outputBaseExists(path); index++ {
		path = filepath.Join(dir, fmt.Sprintf("%s_%d", base, index))
	}
	return path, nil
}

func outputBaseExists(base string) bool {
	for _, ext := range []string{".flv", ".ts", ".mp4", ".aac", ".mp3"} {
		if _, err := os.Stat(base + ext); err == nil {
			return true
		}
	}
	return false
}

func sanitizeFilename(value string) string {
	value = strings.TrimSpace(value)
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\r', '\n':
			b.WriteRune('_')
		default:
			if r >= 32 {
				b.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(b.String())
}
