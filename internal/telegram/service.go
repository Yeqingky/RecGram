package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/styling"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/Yeqingky/RecGram/internal/store"
)

const (
	standardFileSizeLimit = store.StandardFileSizeLimitBytes
	premiumFileSizeLimit  = store.PremiumFileSizeLimitBytes
)

func fileSizeLimit(premium, premium4GB bool) int64 {
	if premium && premium4GB {
		return premiumFileSizeLimit
	}
	return standardFileSizeLimit
}

var (
	// ErrNotConfigured 表示 Telegram 账号尚未完成必要配置.
	ErrNotConfigured = errors.New("Telegram 未配置")
	// ErrNotAuthorized 表示 Telegram 账号尚未登录.
	ErrNotAuthorized = errors.New("Telegram 未登录")
	// ErrAccountNotFound 表示 Telegram 账号不存在.
	ErrAccountNotFound = errors.New("Telegram 账号不存在")
)

// Status 表示 Telegram 账号当前状态.
type Status struct {
	Mode       string `json:"mode"`
	Configured bool   `json:"configured"`
	Authorized bool   `json:"authorized"`
	Account    string `json:"account,omitempty"`
	UserID     int64  `json:"user_id,omitempty"`
	Premium    bool   `json:"premium"`
	Error      string `json:"error,omitempty"`
}

// LoginResult 表示用户账号登录流程的当前状态.
type LoginResult struct {
	State       string `json:"state"`
	Message     string `json:"message,omitempty"`
	ResendAfter int64  `json:"resend_after,omitempty"`
}

type sessionStorage struct {
	store       *store.Store
	accountID   int64
	fingerprint string
}

func (s *sessionStorage) LoadSession(context.Context) ([]byte, error) {
	data, ok, err := s.store.LoadTelegramSession(s.accountID, s.fingerprint)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, session.ErrNotFound
	}
	return data, nil
}

func (s *sessionStorage) StoreSession(_ context.Context, data []byte) error {
	return s.store.SaveTelegramSession(s.accountID, s.fingerprint, data)
}

type command struct {
	ctx    context.Context
	fn     func(context.Context, *telegram.Client, *worker) (any, error)
	result chan commandResult
}

type commandResult struct {
	value any
	err   error
}

type worker struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	storage *sessionStorage
	cmds    chan command

	cfgMu    sync.RWMutex
	account  store.TelegramAccount
	onStatus func(accountID int64, authorized bool, account string, userID int64, premium bool)

	errMu     sync.RWMutex
	lastError string

	authMu       sync.Mutex
	loginSession *auth.Session
}

func newWorker(parent context.Context, account store.TelegramAccount, st *store.Store, onStatus func(accountID int64, authorized bool, account string, userID int64, premium bool)) *worker {
	ctx, cancel := context.WithCancel(parent)
	w := &worker{
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		storage:  &sessionStorage{store: st, accountID: account.ID, fingerprint: accountFingerprint(account)},
		cmds:     make(chan command, 16),
		account:  account,
		onStatus: onStatus,
	}
	go w.run()
	return w
}

func (w *worker) config() store.TelegramAccount {
	w.cfgMu.RLock()
	defer w.cfgMu.RUnlock()
	return w.account
}

func (w *worker) setAccount(account store.TelegramAccount) {
	w.cfgMu.Lock()
	w.account = account
	w.cfgMu.Unlock()
}

func (w *worker) setError(msg string) {
	w.errMu.Lock()
	w.lastError = msg
	w.errMu.Unlock()
}

func (w *worker) getError() string {
	w.errMu.RLock()
	defer w.errMu.RUnlock()
	return w.lastError
}

func (w *worker) updateStatus(authorized bool, user *tg.User) {
	accountName := ""
	var userID int64
	premium := false
	if authorized && user != nil {
		accountName = userDisplayName(user)
		userID = user.ID
		premium = user.Premium
	}
	if err := w.storage.store.UpdateTelegramAccountStatus(w.storage.accountID, authorized, accountName, userID, premium); err != nil {
		return
	}
	if w.onStatus != nil {
		w.onStatus(w.storage.accountID, authorized, accountName, userID, premium)
	}
}

// do 将命令交给 worker 并发执行, 授权检查与登录流程由 authMu 串行化.
func (w *worker) do(ctx context.Context, fn func(context.Context, *telegram.Client, *worker) (any, error)) (any, error) {
	cmd := command{ctx: ctx, fn: fn, result: make(chan commandResult, 1)}
	select {
	case w.cmds <- cmd:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.ctx.Done():
		return nil, ErrNotConfigured
	}
	select {
	case res := <-cmd.result:
		return res.value, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.ctx.Done():
		return nil, ErrNotConfigured
	}
}

func (w *worker) stop() {
	w.cancel()
	select {
	case <-w.done:
	case <-time.After(5 * time.Second):
	}
}

func (w *worker) run() {
	defer close(w.done)
	for {
		if w.ctx.Err() != nil {
			return
		}
		account := w.config()
		client := telegram.NewClient(account.APIID, account.APIHash, telegram.Options{
			SessionStorage: w.storage,
			NoUpdates:      true,
		})
		err := client.Run(w.ctx, func(ctx context.Context) error {
			w.authMu.Lock()
			w.loginSession = nil
			syncCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			_, syncErr := w.ensureAuthorizedLocked(syncCtx, client, true)
			cancel()
			w.authMu.Unlock()
			if syncErr != nil {
				w.setError(syncErr.Error())
			} else {
				w.setError("")
			}
			return w.serveCommands(ctx, client)
		})
		if w.ctx.Err() != nil {
			return
		}
		if err != nil {
			w.setError(err.Error())
		} else {
			w.setError("连接已断开")
		}
		select {
		case <-w.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (w *worker) serveCommands(ctx context.Context, client *telegram.Client) error {
	var active sync.WaitGroup
	defer active.Wait()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cmd := <-w.cmds:
			active.Add(1)
			go func() {
				defer active.Done()
				w.executeCommand(ctx, client, cmd)
			}()
		}
	}
}

func (w *worker) executeCommand(connCtx context.Context, client *telegram.Client, cmd command) {
	if err := cmd.ctx.Err(); err != nil {
		cmd.result <- commandResult{err: err}
		return
	}
	opCtx, cancel := context.WithCancel(cmd.ctx)
	stop := context.AfterFunc(connCtx, cancel)
	value, cmdErr := cmd.fn(opCtx, client, w)
	stop()
	cancel()
	cmd.result <- commandResult{value: value, err: cmdErr}
}

func (w *worker) ensureAuthorized(ctx context.Context, client *telegram.Client, allowBotLogin bool) (*auth.Status, error) {
	w.authMu.Lock()
	defer w.authMu.Unlock()
	return w.ensureAuthorizedLocked(ctx, client, allowBotLogin)
}

func (w *worker) ensureAuthorizedLocked(ctx context.Context, client *telegram.Client, allowBotLogin bool) (*auth.Status, error) {
	status, err := client.Auth().Status(ctx)
	if err != nil {
		return nil, err
	}
	account := w.config()
	if status.Authorized {
		w.updateStatus(true, status.User)
		return status, nil
	}
	if allowBotLogin && account.Mode == "bot" && account.BotToken != "" {
		if _, err := client.Auth().Bot(ctx, account.BotToken); err != nil {
			w.updateStatus(false, nil)
			return nil, err
		}
		status, err = client.Auth().Status(ctx)
		if err != nil {
			return nil, err
		}
		if status.Authorized {
			w.updateStatus(true, status.User)
			return status, nil
		}
	}
	w.updateStatus(false, nil)
	return nil, ErrNotAuthorized
}

// VideoMeta 表示视频消息的元数据.
type VideoMeta struct {
	Duration      time.Duration
	Width, Height int
}

// UploadProgress 表示当前文件的上传进度.
type UploadProgress struct {
	Uploaded int64
	Total    int64
	Speed    int64
}

// UploadProgressFunc 接收上传进度更新.
type UploadProgressFunc func(UploadProgress)

type uploadProgressReporter struct {
	total      int64
	onProgress UploadProgressFunc
	mu         sync.Mutex
	reported   int64
	lastTime   time.Time
	lastBytes  int64
	speed      float64
}

func newUploadProgressReporter(total int64, onProgress UploadProgressFunc) *uploadProgressReporter {
	return &uploadProgressReporter{total: total, onProgress: onProgress}
}

func (r *uploadProgressReporter) Chunk(_ context.Context, state uploader.ProgressState) error {
	if r == nil || r.onProgress == nil || state.Uploaded <= 0 {
		return nil
	}
	now := time.Now()
	total := state.Total
	if total <= 0 {
		total = r.total
	}
	r.mu.Lock()
	if state.Uploaded <= r.reported {
		r.mu.Unlock()
		return nil
	}
	if r.lastTime.IsZero() {
		r.lastTime = now
		r.lastBytes = state.Uploaded
	} else if elapsed := now.Sub(r.lastTime); elapsed >= 200*time.Millisecond {
		instant := float64(state.Uploaded-r.lastBytes) / elapsed.Seconds()
		if r.speed == 0 {
			r.speed = instant
		} else {
			r.speed = r.speed*0.7 + instant*0.3
		}
		r.lastTime = now
		r.lastBytes = state.Uploaded
	}
	r.reported = state.Uploaded
	uploaded := state.Uploaded
	speed := int64(r.speed)
	r.mu.Unlock()
	r.onProgress(UploadProgress{Uploaded: uploaded, Total: total, Speed: speed})
	return nil
}

func (w *worker) sendFile(ctx context.Context, client *telegram.Client, target, path, caption string, video *VideoMeta, onProgress UploadProgressFunc) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return errors.New("未配置 Telegram 发送目标")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("读取录制文件失败: %w", err)
	}
	if info.IsDir() {
		return errors.New("录制文件不是普通文件")
	}
	authStatus, err := w.ensureAuthorized(ctx, client, true)
	if err != nil {
		return err
	}
	settings, err := w.storage.store.GetSettings()
	if err != nil {
		return fmt.Errorf("读取单文件大小设置失败: %w", err)
	}
	limit := fileSizeLimit(authStatus.User != nil && authStatus.User.Premium, settings.Premium4GBUpload)
	if info.Size() > limit {
		return fmt.Errorf("文件超过 Telegram 单文件 %d MiB 限制", limit/(1024*1024))
	}
	numericID, isNumeric := parseNumericTarget(target)

	for attempt := 0; attempt < 4; attempt++ {
		up := client.Uploader()
		if onProgress != nil {
			up = up.WithProgress(newUploadProgressReporter(info.Size(), onProgress))
		}
		uploaded, err := up.FromPath(ctx, path)
		if err != nil {
			waited, waitErr := handleFloodWait(ctx, err, attempt)
			if waitErr != nil {
				return waitErr
			}
			if waited {
				continue
			}
		}
		builder := message.UploadedDocument(uploaded, styling.Plain(caption)).
			Filename(filepath.Base(path))
		var document message.MediaOption
		if video != nil {
			document = builder.
				Video().
				SupportsStreaming().
				Resolution(video.Width, video.Height).
				Duration(video.Duration)
		} else {
			document = builder.ForceFile(true)
		}
		sender := message.NewSender(client.API()).WithUploader(client.Uploader())
		var sendErr error
		if isNumeric {
			peer, err := resolveNumericPeer(ctx, client.API(), numericID, w.config().Mode == "bot")
			if err != nil {
				return err
			}
			_, sendErr = sender.To(peer).Media(ctx, document)
		} else {
			_, sendErr = sender.Resolve(target).Media(ctx, document)
		}
		if sendErr == nil {
			return nil
		}
		waited, waitErr := handleFloodWait(ctx, sendErr, attempt)
		if waitErr != nil {
			return waitErr
		}
		if !waited {
			return sendErr
		}
	}
	return errors.New("Telegram 上传失败: 重试次数过多")
}

func (w *worker) sendText(ctx context.Context, client *telegram.Client, target, text string) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return errors.New("未配置 Telegram 发送目标")
	}
	if _, err := w.ensureAuthorized(ctx, client, true); err != nil {
		return err
	}
	sender := message.NewSender(client.API())
	numericID, isNumeric := parseNumericTarget(target)
	for attempt := 0; attempt < 4; attempt++ {
		var sendErr error
		if isNumeric {
			peer, err := resolveNumericPeer(ctx, client.API(), numericID, w.config().Mode == "bot")
			if err != nil {
				return err
			}
			_, sendErr = sender.To(peer).Text(ctx, text)
		} else {
			_, sendErr = sender.Resolve(target).Text(ctx, text)
		}
		if sendErr == nil {
			return nil
		}
		waited, waitErr := handleFloodWait(ctx, sendErr, attempt)
		if waitErr != nil {
			return waitErr
		}
		if !waited {
			return sendErr
		}
	}
	return errors.New("Telegram 发送失败: 重试次数过多")
}

func parseNumericTarget(target string) (int64, bool) {
	if id, err := strconv.ParseInt(target, 10, 64); err == nil {
		return id, true
	}
	return 0, false
}

func handleFloodWait(ctx context.Context, err error, attempt int) (bool, error) {
	wait, ok := tgerr.AsFloodWait(err)
	if !ok {
		return false, err
	}
	if attempt >= 3 {
		return false, err
	}
	if wait > 2*time.Minute {
		return false, fmt.Errorf("Telegram 触发限流, 需要等待 %s: %w", wait, err)
	}
	timer := time.NewTimer(wait + time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func resolveNumericPeer(ctx context.Context, api *tg.Client, id int64, isBot bool) (tg.InputPeerClass, error) {
	var channelID int64
	if id <= -1000000000000 {
		channelID = -id - 1000000000000
	}
	if isBot {
		switch {
		case channelID != 0:
			if peer, err := resolveChannelByID(ctx, api, channelID); err == nil {
				return peer, nil
			}
			return nil, fmt.Errorf("无法解析目标 %d: 请确认机器人已加入该频道或群组并拥有发言权限, 或改用 @username / t.me 链接", id)
		case id < 0:
			return &tg.InputPeerChat{ChatID: -id}, nil
		case id > 0:
			users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUser{UserID: id, AccessHash: 0}})
			if err == nil {
				for _, u := range users {
					if user, ok := u.AsNotEmpty(); ok && user.ID == id {
						return user.AsInputPeer(), nil
					}
				}
			}
			return nil, fmt.Errorf("无法解析目标用户 %d: 请确认该用户曾与机器人对话, 或改用 @username", id)
		}
	}
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{},
		Limit:      100,
	})
	if err == nil {
		var chats []tg.ChatClass
		var users []tg.UserClass
		switch d := dialogs.(type) {
		case *tg.MessagesDialogs:
			chats, users = d.Chats, d.Users
		case *tg.MessagesDialogsSlice:
			chats, users = d.Chats, d.Users
		}
		for _, chat := range chats {
			switch c := chat.(type) {
			case *tg.Channel:
				if channelID != 0 && c.ID == channelID {
					return c.AsInputPeer(), nil
				}
				if id < 0 && c.ID == -id {
					return c.AsInputPeer(), nil
				}
			case *tg.Chat:
				if id < 0 && c.ID == -id {
					return c.AsInputPeer(), nil
				}
			}
		}
		for _, u := range users {
			user, ok := u.AsNotEmpty()
			if ok && user.ID == id {
				return user.AsInputPeer(), nil
			}
		}
	}
	if channelID != 0 {
		if peer, err := resolveChannelByID(ctx, api, channelID); err == nil {
			return peer, nil
		}
		return nil, fmt.Errorf("未在会话列表中找到目标 %d, 请先将账号加入目标频道或群组并确保有发言权限", id)
	}
	if id < 0 {
		return &tg.InputPeerChat{ChatID: -id}, nil
	}
	return nil, fmt.Errorf("未在会话列表中找到目标用户 %d", id)
}

func fetchPeerTitle(ctx context.Context, api *tg.Client, peer tg.InputPeerClass) (string, error) {
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		result, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{
			&tg.InputChannel{ChannelID: p.ChannelID, AccessHash: p.AccessHash},
		})
		if err != nil {
			return "", err
		}
		for _, chat := range result.GetChats() {
			if channel, ok := chat.(*tg.Channel); ok && channel.ID == p.ChannelID {
				if channel.Title != "" {
					return channel.Title, nil
				}
				if channel.Username != "" {
					return channel.Username, nil
				}
			}
		}
	case *tg.InputPeerChat:
		result, err := api.MessagesGetChats(ctx, []int64{p.ChatID})
		if err != nil {
			return "", err
		}
		for _, chat := range result.GetChats() {
			if c, ok := chat.(*tg.Chat); ok && c.ID == p.ChatID && c.Title != "" {
				return c.Title, nil
			}
		}
	case *tg.InputPeerUser:
		users, err := api.UsersGetUsers(ctx, []tg.InputUserClass{
			&tg.InputUser{UserID: p.UserID, AccessHash: p.AccessHash},
		})
		if err != nil {
			return "", err
		}
		for _, entry := range users {
			if user, ok := entry.AsNotEmpty(); ok && user.ID == p.UserID {
				if user.Username != "" {
					return "@" + user.Username, nil
				}
				return userDisplayName(user), nil
			}
		}
	}
	return "", errors.New("未找到频道/群组名称")
}

func (w *worker) resolveTargetTitle(ctx context.Context, client *telegram.Client, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", errors.New("未配置 Telegram 发送目标")
	}
	var peer tg.InputPeerClass
	var err error
	if numericID, ok := parseNumericTarget(target); ok {
		peer, err = resolveNumericPeer(ctx, client.API(), numericID, w.config().Mode == "bot")
	} else {
		peer, err = message.NewSender(client.API()).Resolve(target).AsInputPeer(ctx)
	}
	if err != nil {
		return "", err
	}
	return fetchPeerTitle(ctx, client.API(), peer)
}

func resolveChannelByID(ctx context.Context, api *tg.Client, channelID int64) (tg.InputPeerClass, error) {
	result, err := api.ChannelsGetChannels(ctx, []tg.InputChannelClass{
		&tg.InputChannel{ChannelID: channelID, AccessHash: 0},
	})
	if err != nil {
		return nil, err
	}
	for _, chat := range result.GetChats() {
		channel, ok := chat.(*tg.Channel)
		if !ok || channel.ID != channelID {
			continue
		}
		if _, ok := channel.GetAccessHash(); !ok {
			return nil, errors.New("频道缺少 access_hash")
		}
		return channel.AsInputPeer(), nil
	}
	return nil, errors.New("未找到频道")
}

// Service 管理多个 Telegram 账号的客户端、登录流程与文件发送.
type Service struct {
	ctx    context.Context
	cancel context.CancelFunc
	st     *store.Store

	configMu sync.Mutex
	mu       sync.RWMutex
	accounts map[int64]store.TelegramAccount
	workers  map[int64]*worker
}

// NewService 创建 Telegram 服务.
func NewService(parent context.Context, st *store.Store) *Service {
	ctx, cancel := context.WithCancel(parent)
	return &Service{
		ctx:      ctx,
		cancel:   cancel,
		st:       st,
		accounts: make(map[int64]store.TelegramAccount),
		workers:  make(map[int64]*worker),
	}
}

// Close 关闭 Telegram 服务.
func (s *Service) Close() {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.mu.Lock()
	workers := make([]*worker, 0, len(s.workers))
	for _, w := range s.workers {
		workers = append(workers, w)
	}
	s.workers = make(map[int64]*worker)
	s.accounts = make(map[int64]store.TelegramAccount)
	s.mu.Unlock()
	for _, w := range workers {
		w.stop()
	}
	s.cancel()
}

// Configure 新增或更新一个 Telegram 账号的运行配置.
func (s *Service) Configure(account store.TelegramAccount) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	s.mu.Lock()
	oldWorker := s.workers[account.ID]
	oldAccount, hadAccount := s.accounts[account.ID]
	s.accounts[account.ID] = account
	valid := accountValid(account)
	if oldWorker != nil && hadAccount && oldAccount.Mode == account.Mode &&
		accountFingerprint(oldAccount) == accountFingerprint(account) && valid {
		oldWorker.setAccount(account)
		s.mu.Unlock()
		return nil
	}
	if oldWorker != nil {
		delete(s.workers, account.ID)
	}
	s.mu.Unlock()

	if oldWorker != nil {
		oldWorker.stop()
	}
	if !valid {
		return nil
	}
	w := newWorker(s.ctx, account, s.st, s.updateAccountStatus)
	s.mu.Lock()
	s.workers[account.ID] = w
	s.mu.Unlock()
	return nil
}

func (s *Service) updateAccountStatus(accountID int64, authorized bool, accountName string, userID int64, premium bool) {
	s.mu.Lock()
	if account, ok := s.accounts[accountID]; ok {
		account.Authorized = authorized
		account.Account = accountName
		account.UserID = userID
		account.Premium = premium
		s.accounts[accountID] = account
	}
	s.mu.Unlock()
}

// RemoveAccount 停止并移除一个 Telegram 账号运行实例.
func (s *Service) RemoveAccount(accountID int64) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.mu.Lock()
	w := s.workers[accountID]
	delete(s.workers, accountID)
	delete(s.accounts, accountID)
	s.mu.Unlock()
	if w != nil {
		w.stop()
	}
}

// StatusFromAccount 根据持久化的账号信息构造状态.
func StatusFromAccount(account store.TelegramAccount) Status {
	status := Status{Mode: account.Mode, Configured: accountValid(account)}
	if !status.Configured {
		status.Error = ErrNotConfigured.Error()
		return status
	}
	status.Authorized = account.Authorized
	status.Account = account.Account
	status.UserID = account.UserID
	status.Premium = account.Premium
	return status
}

// Status 返回指定账号的持久化状态.
func (s *Service) Status(accountID int64) Status {
	s.mu.RLock()
	account, hadAccount := s.accounts[accountID]
	s.mu.RUnlock()
	if !hadAccount {
		return Status{Error: ErrAccountNotFound.Error()}
	}
	return StatusFromAccount(account)
}

// RefreshStatus 主动从 Telegram 刷新账号状态并持久化.
func (s *Service) RefreshStatus(ctx context.Context, accountID int64) (Status, error) {
	w := s.getWorker(accountID)
	if w == nil {
		s.mu.RLock()
		_, hadAccount := s.accounts[accountID]
		s.mu.RUnlock()
		if !hadAccount {
			return Status{}, ErrAccountNotFound
		}
		return Status{}, ErrNotConfigured
	}
	opCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := w.do(opCtx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		_, err := w.ensureAuthorized(clientCtx, client, true)
		if errors.Is(err, ErrNotAuthorized) {
			return nil, nil
		}
		return nil, err
	})
	if err != nil {
		return Status{}, err
	}
	return s.Status(accountID), nil
}

// StartLogin 为指定用户账号发送登录验证码.
func (s *Service) StartLogin(ctx context.Context, accountID int64) (LoginResult, error) {
	return s.runLogin(ctx, accountID, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		account := w.config()
		if account.Mode != "user" {
			return nil, errors.New("当前不是用户账号模式")
		}
		loginCtx, cancel := context.WithTimeout(clientCtx, 30*time.Second)
		defer cancel()
		status, err := client.Auth().Status(loginCtx)
		if err != nil {
			return nil, err
		}
		if status.Authorized {
			w.loginSession = nil
			w.updateStatus(true, status.User)
			return LoginResult{State: "ready", Message: userDisplayName(status.User)}, nil
		}
		w.updateStatus(false, nil)
		w.loginSession = auth.NewSession(client.Auth(), account.Phone, auth.SessionOptions{})
		state, err := w.loginSession.Start(loginCtx)
		if err != nil {
			w.loginSession = nil
			return nil, friendlyAuthError(err)
		}
		return loginResultFromState(w, state), nil
	})
}

// SubmitCode 提交指定用户账号的登录验证码.
func (s *Service) SubmitCode(ctx context.Context, accountID int64, code string) (LoginResult, error) {
	return s.runLogin(ctx, accountID, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		if w.loginSession == nil {
			return nil, errors.New("请先发送验证码")
		}
		loginCtx, cancel := context.WithTimeout(clientCtx, 30*time.Second)
		defer cancel()
		state, err := w.loginSession.Code(loginCtx, strings.TrimSpace(code))
		if err != nil {
			return nil, friendlyAuthError(err)
		}
		return loginResultFromState(w, state), nil
	})
}

// SubmitPassword 提交指定用户账号的两步验证密码.
func (s *Service) SubmitPassword(ctx context.Context, accountID int64, secret string) (LoginResult, error) {
	return s.runLogin(ctx, accountID, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		if w.loginSession == nil {
			return nil, errors.New("请先发送验证码")
		}
		loginCtx, cancel := context.WithTimeout(clientCtx, 30*time.Second)
		defer cancel()
		state, err := w.loginSession.Password(loginCtx, auth.PasswordHashFor([]byte(secret)))
		if err != nil {
			return nil, friendlyAuthError(err)
		}
		return loginResultFromState(w, state), nil
	})
}

func (s *Service) runLogin(ctx context.Context, accountID int64, fn func(context.Context, *telegram.Client, *worker) (any, error)) (LoginResult, error) {
	w := s.getWorker(accountID)
	if w == nil {
		return LoginResult{}, ErrNotConfigured
	}
	opCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	value, err := w.do(opCtx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		w.authMu.Lock()
		defer w.authMu.Unlock()
		return fn(clientCtx, client, w)
	})
	if err != nil {
		return LoginResult{}, err
	}
	result, ok := value.(LoginResult)
	if !ok {
		return LoginResult{}, errors.New("Telegram 登录返回异常")
	}
	return result, nil
}

// SendFile 通过指定账号发送录制文件.
func (s *Service) SendFile(ctx context.Context, accountID int64, targetChat, path, caption string, onProgress UploadProgressFunc) error {
	w := s.getWorker(accountID)
	if w == nil {
		return ErrNotConfigured
	}
	_, err := w.do(ctx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		return nil, w.sendFile(clientCtx, client, targetChat, path, caption, nil, onProgress)
	})
	return err
}

// SendVideo 通过指定账号发送视频文件.
func (s *Service) SendVideo(ctx context.Context, accountID int64, targetChat, path, caption string, meta VideoMeta, onProgress UploadProgressFunc) error {
	w := s.getWorker(accountID)
	if w == nil {
		return ErrNotConfigured
	}
	_, err := w.do(ctx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		return nil, w.sendFile(clientCtx, client, targetChat, path, caption, &meta, onProgress)
	})
	return err
}

// ResolveTargetTitle 解析发送目标对应的频道/群组名称.
func (s *Service) ResolveTargetTitle(ctx context.Context, accountID int64, targetChat string) (string, error) {
	w := s.getWorker(accountID)
	if w == nil {
		return "", ErrNotConfigured
	}
	opCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	value, err := w.do(opCtx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		if _, err := w.ensureAuthorized(clientCtx, client, true); err != nil {
			return nil, err
		}
		return w.resolveTargetTitle(clientCtx, client, targetChat)
	})
	if err != nil {
		return "", err
	}
	title, _ := value.(string)
	return title, nil
}

// SendText 通过指定账号发送文本消息.
func (s *Service) SendText(ctx context.Context, accountID int64, targetChat, text string) error {
	w := s.getWorker(accountID)
	if w == nil {
		return ErrNotConfigured
	}
	opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := w.do(opCtx, func(clientCtx context.Context, client *telegram.Client, w *worker) (any, error) {
		return nil, w.sendText(clientCtx, client, targetChat, text)
	})
	return err
}

func (s *Service) getWorker(accountID int64) *worker {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workers[accountID]
}

func loginResultFromState(w *worker, state auth.State) LoginResult {
	switch s := state.(type) {
	case auth.Ready:
		w.loginSession = nil
		account := ""
		if user, ok := s.Authorization.User.AsNotEmpty(); ok {
			w.updateStatus(true, user)
			account = userDisplayName(user)
		}
		return LoginResult{State: "ready", Message: account}
	case auth.WaitCode:
		res := LoginResult{State: "code", Message: "验证码已发送"}
		if !s.ResendAfter.IsZero() {
			res.ResendAfter = s.ResendAfter.Unix()
		}
		return res
	case auth.WaitPassword:
		return LoginResult{State: "password", Message: "需要两步验证密码"}
	case auth.WaitRegistration:
		return LoginResult{State: "registration", Message: "该手机号尚未注册 Telegram 账号"}
	case auth.WaitEmailAddress:
		return LoginResult{State: "email", Message: "需要绑定邮箱, 暂不支持"}
	case auth.WaitEmailCode:
		return LoginResult{State: "email", Message: "需要邮箱验证码, 暂不支持"}
	default:
		return LoginResult{State: "unknown", Message: fmt.Sprintf("未支持的登录状态: %T", state)}
	}
}

func friendlyAuthError(err error) error {
	switch {
	case tgerr.Is(err, "PHONE_CODE_INVALID"):
		return errors.New("验证码错误")
	case tgerr.Is(err, "PHONE_CODE_EXPIRED"):
		return errors.New("验证码已过期, 请重新发送")
	case tgerr.Is(err, "PHONE_CODE_EMPTY"):
		return errors.New("验证码不能为空")
	case tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return errors.New("两步验证密码错误")
	case tgerr.Is(err, "PHONE_NUMBER_INVALID"):
		return errors.New("手机号格式无效")
	case tgerr.Is(err, "PHONE_NUMBER_BANNED"):
		return errors.New("该手机号已被 Telegram 封禁")
	case tgerr.Is(err, "AUTH_KEY_UNREGISTERED"):
		return errors.New("登录会话已失效, 请重新发送验证码")
	default:
		return err
	}
}

func userDisplayName(user *tg.User) string {
	if user == nil {
		return ""
	}
	if user.Username != "" {
		return "@" + user.Username
	}
	name := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if name != "" {
		return name
	}
	return strconv.FormatInt(user.ID, 10)
}

func accountValid(account store.TelegramAccount) bool {
	if account.APIID <= 0 || strings.TrimSpace(account.APIHash) == "" {
		return false
	}
	switch account.Mode {
	case "bot":
		return strings.TrimSpace(account.BotToken) != ""
	case "user":
		return strings.TrimSpace(account.Phone) != ""
	default:
		return false
	}
}

func accountFingerprint(account store.TelegramAccount) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%d|%s|%s|%s", account.Mode, account.APIID, account.APIHash, account.BotToken, account.Phone)
	return hex.EncodeToString(h.Sum(nil))
}
