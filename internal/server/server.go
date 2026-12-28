package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Yeqingky/RecGram/internal/bililive"
	"github.com/Yeqingky/RecGram/internal/ffmpeg"
	"github.com/Yeqingky/RecGram/internal/recorder"
	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
	"github.com/Yeqingky/RecGram/internal/templating"
)

// Server 聚合录制管理、Telegram 服务与 HTTP API.
type Server struct {
	ctx                      context.Context
	cancel                   context.CancelFunc
	st                       *store.Store
	dataDir                  string
	rec                      *recorder.Manager
	tg                       *telegram.Service
	router                   *gin.Engine
	webFS                    fs.FS
	webHandler               http.Handler
	convertWake              chan struct{}
	sendWake                 chan struct{}
	targetWake               chan struct{}
	queueWake                chan struct{}
	targetBroker             *sseBroker
	queueBroker              *sseBroker
	queueSnapshot            []byte
	queueMetaSnapshot        []byte
	queueDynamicMetaSnapshot []byte
	queueMetaVersion         int64
	auth                     authCredentials
	wg                       sync.WaitGroup
	queueSyncMu              sync.Mutex

	taskMu         sync.Mutex
	convertTasks   map[int64]*activeTask
	sendTasks      map[int64]*activeTask
	sendProgress   map[int64]queueSendProgressDTO
	convertBlocked map[int64]time.Time
}

type activeTask struct {
	recording store.Recording
	taskRowID int64
	cancel    context.CancelFunc
	paused    bool
}

var errTaskNotActive = errors.New("任务未在运行")

// New 创建后端服务.
func New(parent context.Context, st *store.Store, dataDir string, interval time.Duration) (*Server, error) {
	ctx, cancel := context.WithCancel(parent)
	s := &Server{
		ctx:            ctx,
		cancel:         cancel,
		st:             st,
		dataDir:        dataDir,
		convertWake:    make(chan struct{}, 1),
		sendWake:       make(chan struct{}, 1),
		targetWake:     make(chan struct{}, 1),
		queueWake:      make(chan struct{}, 1),
		targetBroker:   newSSEBroker(),
		queueBroker:    newSSEBroker(),
		convertTasks:   make(map[int64]*activeTask),
		sendTasks:      make(map[int64]*activeTask),
		sendProgress:   make(map[int64]queueSendProgressDTO),
		convertBlocked: make(map[int64]time.Time),
	}
	auth, initialPassword, created, err := ensureAuth(st)
	if err != nil {
		cancel()
		return nil, err
	}
	if created {
		log.Printf("首次启动登录账号: 用户名: %s, 密码: %s", auth.username, initialPassword)
	}
	s.auth = auth
	initialSettings, settingsErr := st.GetSettings()
	if settingsErr != nil {
		log.Printf("读取设置失败: %v", settingsErr)
	}
	rec, err := recorder.NewManager(recorder.Options{
		OutputDir: filepath.Join(dataDir, "recordings"),
		Interval:  interval,
		OnRecord:  s.handleRecordingEvent,
		OnChange: func() {
			s.triggerQueueUpdate()
		},
		NewLive:          bililive.New,
		FilenameTemplate: initialSettings.FilenameTemplate,
		TargetVariables: func(url string) map[string]string {
			target, err := st.GetTargetByURL(url)
			if err != nil {
				return nil
			}
			return target.CustomVariables
		},
	})
	if err != nil {
		cancel()
		return nil, err
	}
	s.rec = rec
	if settingsErr == nil {
		if initialSettings.MonitorIntervalSeconds > 0 {
			rec.SetDefaultInterval(time.Duration(initialSettings.MonitorIntervalSeconds) * time.Second)
		}
		rec.SetMaxRecordings(initialSettings.MaxRecordingConcurrency)
		rec.SetPartSizeLimit(initialSettings.SingleFileSizeLimitBytes())
	}
	s.tg = telegram.NewService(ctx, st)
	if accounts, err := st.ListTelegramAccounts(); err != nil {
		log.Printf("读取 Telegram 账号失败: %v", err)
	} else {
		for _, account := range accounts {
			if err := s.tg.Configure(account); err != nil {
				log.Printf("初始化 Telegram 账号 %d 失败: %v", account.ID, err)
			}
		}
	}
	if err := st.ResetUploadingRecordings(); err != nil {
		log.Printf("重置任务状态失败: %v", err)
	}
	if err := st.RecoverInterruptedQueueTasks(time.Now().Unix()); err != nil {
		log.Printf("重置队列任务状态失败: %v", err)
	}
	if err := st.FailOrphanedRecordings(time.Now().Unix()); err != nil {
		log.Printf("清理失效 Telegram 账号录制失败: %v", err)
	}
	if err := cleanupConvertTempFiles(filepath.Join(dataDir, "converted")); err != nil {
		log.Printf("清理转码临时文件失败: %v", err)
	}
	if err := cleanupRecordingTempFiles(filepath.Join(dataDir, "recordings")); err != nil {
		log.Printf("清理录制临时文件失败: %v", err)
	}
	s.setupRouter()
	s.wg.Add(4)
	go func() {
		defer s.wg.Done()
		s.eventLoop()
	}()
	go func() {
		defer s.wg.Done()
		s.convertLoop()
	}()
	go func() {
		defer s.wg.Done()
		s.sendLoop()
	}()
	go func() {
		defer s.wg.Done()
		s.cleanupLoop()
	}()
	s.triggerQueues()
	return s, nil
}

// Handler 返回 HTTP 处理器.
func (s *Server) Handler() http.Handler {
	return s.router
}

// SyncTargets 将数据库中的监听目标恢复到录制管理器.
func (s *Server) SyncTargets() error {
	settings, err := s.st.GetSettings()
	if err != nil {
		return err
	}
	targets, err := s.st.ListTargets()
	if err != nil {
		return err
	}
	for _, target := range targets {
		seconds := settings.MonitorIntervalSeconds
		if target.MonitorIntervalSeconds != nil && *target.MonitorIntervalSeconds > 0 {
			seconds = *target.MonitorIntervalSeconds
		}
		if _, err := s.rec.AddTarget(target.URL, target.Enabled, time.Duration(seconds)*time.Second); err != nil && !errors.Is(err, recorder.ErrTargetExists) {
			log.Printf("恢复监听目标 %s 失败: %v", target.URL, err)
		}
	}
	return nil
}

func (s *Server) applyMonitorIntervals() {
	settings, err := s.st.GetSettings()
	if err != nil {
		log.Printf("读取设置失败: %v", err)
		return
	}
	targets, err := s.st.ListTargets()
	if err != nil {
		log.Printf("读取监听目标失败: %v", err)
		return
	}
	for _, target := range targets {
		seconds := settings.MonitorIntervalSeconds
		if target.MonitorIntervalSeconds != nil && *target.MonitorIntervalSeconds > 0 {
			seconds = *target.MonitorIntervalSeconds
		}
		s.rec.SetTargetInterval(target.URL, time.Duration(seconds)*time.Second)
	}
}

// Close 关闭后台任务与服务.
func (s *Server) Close() {
	s.cancel()
	if s.rec != nil {
		s.rec.Close()
	}
	if s.tg != nil {
		s.tg.Close()
	}
	s.wg.Wait()
}

func (s *Server) triggerTargetUpdate() {
	select {
	case s.targetWake <- struct{}{}:
	default:
	}
}

func (s *Server) triggerQueueUpdate() {
	select {
	case s.queueWake <- struct{}{}:
	default:
	}
}

func (s *Server) triggerConvert() {
	select {
	case s.convertWake <- struct{}{}:
	default:
	}
	s.triggerQueueUpdate()
}

func (s *Server) triggerSend() {
	select {
	case s.sendWake <- struct{}{}:
	default:
	}
	s.triggerQueueUpdate()
}

func (s *Server) triggerQueues() {
	s.triggerConvert()
	s.triggerSend()
}

func (s *Server) failUnfinishedRecordingTask(event recorder.RecordingEvent) {
	s.queueSyncMu.Lock()
	defer s.queueSyncMu.Unlock()
	message := event.Error
	if message == "" {
		message = "录制失败"
	}
	timestamp := event.CompletedAt.Unix()
	if timestamp == 0 {
		timestamp = time.Now().Unix()
	}
	task, err := s.st.GetUnfinishedRecordingQueueTaskByURL(event.URL)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.st.CreateQueueTask(store.QueueHistory{
			Queue:      "recording",
			HostName:   event.HostName,
			RoomName:   event.RoomName,
			TargetURL:  event.URL,
			Status:     "failed",
			Message:    message,
			CreatedAt:  timestamp,
			FinishedAt: timestamp,
		}); err != nil {
			log.Printf("保存录制失败队列任务失败: %v", err)
		}
		s.triggerQueueUpdate()
		return
	}
	if err != nil {
		log.Printf("读取录制队列任务失败: %v", err)
		return
	}
	if err := s.st.UpdateQueueTask(task.ID, "failed", message, timestamp); err != nil {
		log.Printf("更新录制队列任务失败: %v", err)
		return
	}
	s.triggerQueueUpdate()
}

func (s *Server) handleRecordingEvent(event recorder.RecordingEvent) {
	if len(event.Files) == 0 {
		if event.Status == "failed" {
			s.failUnfinishedRecordingTask(event)
		}
		return
	}
	status := "skipped"
	var accountID, targetID int64
	var chatID string
	if target, err := s.st.GetTargetByURL(event.URL); err == nil && target.TelegramAccountID > 0 && target.TelegramTargetID > 0 {
		if tgTarget, err := s.st.GetTelegramTarget(target.TelegramTargetID); err == nil &&
			tgTarget.AccountID == target.TelegramAccountID && tgTarget.ChatID != "" {
			accountID = target.TelegramAccountID
			targetID = target.TelegramTargetID
			chatID = tgTarget.ChatID
			status = "pending"
		}
	}
	recordErr := ""
	if event.Status == "failed" {
		recordErr = event.Error
		if recordErr == "" {
			recordErr = "录制失败"
		}
	}
	createdAt := event.CompletedAt.Unix()
	if createdAt == 0 {
		createdAt = time.Now().Unix()
	}
	files := make([]store.RecordingFile, 0, len(event.Files))
	fileSize := int64(0)
	for _, file := range event.Files {
		files = append(files, store.RecordingFile{Path: file.Path, Size: file.Size})
		fileSize += file.Size
	}
	firstPath := files[0].Path
	rec := store.Recording{
		TargetURL:         event.URL,
		LiveID:            event.LiveID,
		Platform:          event.Platform,
		HostName:          event.HostName,
		RoomName:          event.RoomName,
		FilePath:          firstPath,
		FileName:          filepath.Base(firstPath),
		FileSize:          fileSize,
		Files:             files,
		Status:            status,
		Error:             recordErr,
		TelegramAccountID: accountID,
		TelegramTargetID:  targetID,
		TelegramChat:      chatID,
		CreatedAt:         createdAt,
	}
	recID, inserted, err := s.st.InsertRecording(rec)
	if err != nil {
		log.Printf("保存录制记录失败: %v", err)
		return
	}
	if !inserted {
		return
	}
	rec.ID = recID
	taskID, err := s.ensureRecordingTaskForEvent(rec, createdAt)
	if err != nil {
		log.Printf("保存录制队列任务失败: %v", err)
		return
	}
	rec.TaskID = taskID
	switch status {
	case "pending":
		if _, err := s.ensureStageTask("convert", &rec); err != nil {
			log.Printf("创建队列任务失败: %v", err)
		}
		s.triggerQueues()
	case "skipped":
		if _, err := s.st.CreateQueueTask(store.QueueHistory{
			Queue:       "send",
			TaskID:      rec.TaskID,
			RecordingID: rec.ID,
			FileName:    rec.FileName,
			HostName:    rec.HostName,
			RoomName:    rec.RoomName,
			TargetURL:   rec.TargetURL,
			Status:      "skipped",
			Message:     "未配置 Telegram 发送目标",
			FileSize:    rec.FileSize,
			CreatedAt:   createdAt,
			FinishedAt:  createdAt,
		}); err != nil {
			log.Printf("保存发送队列任务失败: %v", err)
		}
	}
	s.triggerQueueUpdate()
}

func (s *Server) ensureRecordingTaskForEvent(rec store.Recording, finishedAt int64) (int64, error) {
	s.queueSyncMu.Lock()
	defer s.queueSyncMu.Unlock()
	taskStatus := "completed"
	taskMessage := rec.Error
	if rec.Status == "failed" {
		taskStatus = "failed"
	} else if taskMessage != "" {
		taskStatus = "interrupted"
	}
	var taskID int64
	task, err := s.st.GetUnfinishedRecordingQueueTaskByURL(rec.TargetURL)
	if err == nil {
		if err := s.st.FinishRecordingQueueTask(task.ID, rec.ID, rec.FileName, rec.FileSize, rec.HostName, rec.RoomName, rec.TargetURL, finishedAt); err != nil {
			return 0, err
		}
		if taskStatus != "completed" || taskMessage != "" {
			if err := s.st.UpdateQueueTask(task.ID, taskStatus, taskMessage, finishedAt); err != nil {
				return 0, err
			}
		}
		taskID = task.ID
	} else if errors.Is(err, sql.ErrNoRows) {
		taskID, err = s.st.CreateQueueTask(store.QueueHistory{
			Queue:       "recording",
			RecordingID: rec.ID,
			FileName:    rec.FileName,
			HostName:    rec.HostName,
			RoomName:    rec.RoomName,
			TargetURL:   rec.TargetURL,
			Status:      taskStatus,
			Message:     taskMessage,
			FileSize:    rec.FileSize,
			CreatedAt:   rec.CreatedAt,
			FinishedAt:  finishedAt,
		})
		if err != nil {
			return 0, err
		}
	} else {
		return 0, err
	}
	if err := s.st.SetRecordingTaskID(rec.ID, taskID); err != nil {
		return 0, err
	}
	return taskID, nil
}

func (s *Server) ensureRecordingTaskForRecord(rec *store.Recording) error {
	if rec.TaskID == 0 && rec.ID > 0 {
		if fresh, err := s.st.GetRecording(rec.ID); err == nil {
			rec.TaskID = fresh.TaskID
		}
	}
	if rec.TaskID == 0 && rec.ID > 0 {
		if task, err := s.st.GetRecordingQueueTaskByRecording(rec.ID); err == nil {
			if err := s.st.SetRecordingTaskID(rec.ID, task.ID); err != nil {
				return err
			}
			rec.TaskID = task.ID
		}
	}
	if rec.TaskID > 0 {
		return nil
	}
	id, err := s.st.CreateQueueTask(store.QueueHistory{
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
	if err := s.st.SetRecordingTaskID(rec.ID, id); err != nil {
		return err
	}
	rec.TaskID = id
	return nil
}

func (s *Server) ensureStageTask(queue string, rec *store.Recording) (int64, error) {
	s.queueSyncMu.Lock()
	defer s.queueSyncMu.Unlock()
	if err := s.ensureRecordingTaskForRecord(rec); err != nil {
		return 0, err
	}
	if task, err := s.st.GetUnfinishedQueueTaskByRecording(queue, rec.ID); err == nil {
		return task.ID, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if queue == "send" {
		if err := s.st.DeleteUnfinishedQueueTasks("convert", rec.ID); err != nil {
			return 0, err
		}
	}
	return s.st.CreateQueueTask(store.QueueHistory{
		Queue:       queue,
		TaskID:      rec.TaskID,
		RecordingID: rec.ID,
		FileName:    rec.FileName,
		HostName:    rec.HostName,
		RoomName:    rec.RoomName,
		TargetURL:   rec.TargetURL,
		Status:      "queued",
		FileSize:    rec.FileSize,
		CreatedAt:   time.Now().Unix(),
	})
}

func (s *Server) syncPendingStageTasks() error {
	recordings, err := s.st.UnfinishedRecordings(500)
	if err != nil {
		return err
	}
	for index := range recordings {
		rec := recordings[index]
		queue := "send"
		if rec.Status == "pending" && len(rec.Outputs) == 0 {
			queue = "convert"
		}
		if _, err := s.ensureStageTask(queue, &rec); err != nil {
			log.Printf("同步队列任务失败: %v", err)
		}
	}
	return nil
}

func (s *Server) syncRecordingQueueTasks() error {
	s.queueSyncMu.Lock()
	defer s.queueSyncMu.Unlock()
	type desiredTask struct {
		status   string
		fileName string
	}
	rooms := s.rec.Rooms()
	roomMap := make(map[string]recorder.RoomStatus, len(rooms))
	desired := make(map[string]desiredTask)
	for _, room := range rooms {
		roomMap[room.URL] = room
		switch {
		case room.RecordingPreparing:
			desired[room.URL] = desiredTask{status: "preparing", fileName: room.FileName}
		case room.Recording:
			desired[room.URL] = desiredTask{status: "recording", fileName: room.FileName}
		}
	}
	for _, url := range s.rec.QueuedRecordingURLs() {
		if _, ok := desired[url]; !ok {
			desired[url] = desiredTask{status: "queued"}
		}
	}
	existing, err := s.st.ListUnfinishedQueueTasks("recording")
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	now := time.Now().Unix()
	for _, task := range existing {
		desiredTask, ok := desired[task.TargetURL]
		if !ok {
			if err := s.st.UpdateQueueTask(task.ID, "failed", "录制已结束", now); err != nil {
				log.Printf("更新录制队列任务失败: %v", err)
			}
			continue
		}
		seen[task.TargetURL] = true
		if task.Status != desiredTask.status || task.FileName != desiredTask.fileName {
			if err := s.st.UpdateRecordingQueueTask(task.ID, desiredTask.status, desiredTask.fileName); err != nil {
				log.Printf("更新录制队列任务失败: %v", err)
			}
		}
	}
	for url, task := range desired {
		if seen[url] {
			continue
		}
		room := roomMap[url]
		createdAt := room.LastStartTime
		if createdAt == 0 {
			createdAt = now
		}
		if _, err := s.st.CreateQueueTask(store.QueueHistory{
			Queue:     "recording",
			FileName:  task.fileName,
			HostName:  room.HostName,
			RoomName:  room.RoomName,
			TargetURL: url,
			Status:    task.status,
			CreatedAt: createdAt,
		}); err != nil {
			log.Printf("创建录制队列任务失败: %v", err)
		}
	}
	return nil
}

const convertRetryDelay = 30 * time.Second

func (s *Server) addConvertTask(rec store.Recording, taskRowID int64, cancel context.CancelFunc) *activeTask {
	task := &activeTask{recording: rec, taskRowID: taskRowID, cancel: cancel}
	s.taskMu.Lock()
	s.convertTasks[rec.ID] = task
	s.taskMu.Unlock()
	return task
}

func (s *Server) removeConvertTask(id int64, task *activeTask) {
	s.taskMu.Lock()
	if current, ok := s.convertTasks[id]; ok && (task == nil || current == task) {
		delete(s.convertTasks, id)
	}
	s.taskMu.Unlock()
}

func (s *Server) claimConvertTask(id int64, task *activeTask) bool {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	current, ok := s.convertTasks[id]
	if !ok || current != task || task.paused {
		return false
	}
	delete(s.convertTasks, id)
	return true
}

func (s *Server) convertTaskCount() int {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return len(s.convertTasks)
}

func (s *Server) addSendTask(rec store.Recording, taskRowID int64, cancel context.CancelFunc) *activeTask {
	task := &activeTask{recording: rec, taskRowID: taskRowID, cancel: cancel}
	s.taskMu.Lock()
	s.sendTasks[rec.ID] = task
	s.taskMu.Unlock()
	return task
}

func (s *Server) removeSendTask(id int64, task *activeTask) {
	s.taskMu.Lock()
	if current, ok := s.sendTasks[id]; ok && (task == nil || current == task) {
		delete(s.sendTasks, id)
	}
	s.taskMu.Unlock()
}

func (s *Server) claimSendTask(id int64, task *activeTask) bool {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	current, ok := s.sendTasks[id]
	if !ok || current != task || task.paused {
		return false
	}
	delete(s.sendTasks, id)
	return true
}

func (s *Server) sendTaskCount() int {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return len(s.sendTasks)
}

func (s *Server) taskPaused(task *activeTask) bool {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return task.paused
}

func (s *Server) hasActiveTask(recordingID int64) bool {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	if _, ok := s.convertTasks[recordingID]; ok {
		return true
	}
	_, ok := s.sendTasks[recordingID]
	return ok
}

func (s *Server) pauseConvertTask(taskRowID int64) error {
	s.taskMu.Lock()
	var recID int64
	var target *activeTask
	for id, task := range s.convertTasks {
		if task.taskRowID == taskRowID {
			recID = id
			target = task
			break
		}
	}
	if target == nil || target.paused {
		s.taskMu.Unlock()
		return errTaskNotActive
	}
	target.paused = true
	cancel := target.cancel
	s.taskMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.st.PauseQueueTask("convert", taskRowID, recID)
}

func (s *Server) pauseSendTask(taskRowID int64) error {
	s.taskMu.Lock()
	var recID int64
	var target *activeTask
	for id, task := range s.sendTasks {
		if task.taskRowID == taskRowID {
			recID = id
			target = task
			break
		}
	}
	if target == nil || target.paused {
		s.taskMu.Unlock()
		return errTaskNotActive
	}
	target.paused = true
	cancel := target.cancel
	s.taskMu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.st.PauseQueueTask("send", taskRowID, recID)
}

func (s *Server) setSendProgress(taskRowID int64, progress queueSendProgressDTO) {
	s.taskMu.Lock()
	s.sendProgress[taskRowID] = progress
	s.taskMu.Unlock()
}

func (s *Server) updateSendProgress(taskRowID int64, update func(*queueSendProgressDTO)) {
	s.taskMu.Lock()
	if progress, ok := s.sendProgress[taskRowID]; ok {
		update(&progress)
		s.sendProgress[taskRowID] = progress
	}
	s.taskMu.Unlock()
}

func (s *Server) getSendProgress(taskRowID int64) (queueSendProgressDTO, bool) {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	progress, ok := s.sendProgress[taskRowID]
	return progress, ok
}

func (s *Server) clearSendProgress(taskRowID, recordingID int64, task *activeTask) {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	if current, ok := s.sendTasks[recordingID]; ok && current != task {
		return
	}
	delete(s.sendProgress, taskRowID)
}

func (s *Server) convertBlockedUntil(id int64) (time.Time, bool) {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	until, ok := s.convertBlocked[id]
	return until, ok
}

func (s *Server) setConvertBlocked(id int64, until time.Time) {
	s.taskMu.Lock()
	s.convertBlocked[id] = until
	s.taskMu.Unlock()
}

func (s *Server) clearConvertBlocked(id int64) {
	s.taskMu.Lock()
	delete(s.convertBlocked, id)
	s.taskMu.Unlock()
}

func applyTargetConfig(settings *store.Settings, config store.TargetConfig) {
	if config.MonitorIntervalSeconds != nil {
		settings.MonitorIntervalSeconds = *config.MonitorIntervalSeconds
	}
	if config.AutoDeleteOriginalAfterConvert != nil {
		settings.AutoDeleteOriginalAfterConvert = *config.AutoDeleteOriginalAfterConvert
	}
	if config.AutoDeleteConvertedAfterSend != nil {
		settings.AutoDeleteConvertedAfterSend = *config.AutoDeleteConvertedAfterSend
	}
	if config.AutoDeleteOriginalAfterSend != nil {
		settings.AutoDeleteOriginalAfterSend = *config.AutoDeleteOriginalAfterSend
	}
	if settings.AutoDeleteOriginalAfterConvert {
		settings.AutoDeleteOriginalAfterSend = false
	}
}

func (s *Server) effectiveSettings(settings store.Settings, rec store.Recording) store.Settings {
	if target, err := s.st.GetTargetByURL(rec.TargetURL); err == nil {
		applyTargetConfig(&settings, target.TargetConfig)
	}
	return settings
}

func (s *Server) convertLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.convertWake:
		case <-ticker.C:
		}
		for {
			if s.ctx.Err() != nil {
				return
			}
			settings, err := s.st.GetSettings()
			if err != nil {
				log.Printf("读取设置失败: %v", err)
				break
			}
			limit := settings.MaxConvertConcurrency
			if limit > 0 && s.convertTaskCount() >= limit {
				break
			}
			recordings, err := s.st.PendingRecordings(50)
			if err != nil {
				log.Printf("查询待转码录制失败: %v", err)
				break
			}
			now := time.Now()
			var rec store.Recording
			var taskSettings store.Settings
			found := false
			for _, candidate := range recordings {
				effective := s.effectiveSettings(settings, candidate)
				if len(candidate.Outputs) > 0 {
					if _, err := s.ensureStageTask("send", &candidate); err != nil {
						log.Printf("创建发送任务失败: %v", err)
					}
					continue
				}
				if !s.tg.Status(candidate.TelegramAccountID).Authorized {
					continue
				}
				if until, blocked := s.convertBlockedUntil(candidate.ID); blocked && now.Before(until) {
					continue
				}
				rec = candidate
				taskSettings = effective
				found = true
				break
			}
			if !found {
				break
			}
			taskRowID, err := s.ensureStageTask("convert", &rec)
			if err != nil {
				log.Printf("创建转码任务失败: %v", err)
				break
			}
			if err := s.st.UpdateRecordingStatus(rec.ID, "converting", "", 0); err != nil {
				log.Printf("更新转码状态失败: %v", err)
				break
			}
			if err := s.st.UpdateQueueTask(taskRowID, "converting", "", 0); err != nil {
				log.Printf("更新转码队列任务失败: %v", err)
			}
			rec.Status = "converting"
			taskCtx, cancel := context.WithCancel(s.ctx)
			task := s.addConvertTask(rec, taskRowID, cancel)
			s.clearConvertBlocked(rec.ID)
			s.triggerQueueUpdate()
			s.wg.Add(1)
			go s.runConvertTask(taskCtx, rec, taskRowID, taskSettings, task)
		}
	}
}

func (s *Server) runConvertTask(taskCtx context.Context, rec store.Recording, taskRowID int64, settings store.Settings, task *activeTask) {
	defer s.wg.Done()
	defer func() {
		s.removeConvertTask(rec.ID, task)
		s.triggerConvert()
	}()
	outputs, converted, err := s.convertRecording(taskCtx, rec, settings)
	finishedAt := time.Now().Unix()
	if taskCtx.Err() != nil || s.taskPaused(task) {
		removeOutputs(outputs)
		if s.ctx.Err() != nil && !s.taskPaused(task) {
			_ = s.st.UpdateRecordingStatus(rec.ID, "pending", "", 0)
			_ = s.st.UpdateQueueTask(taskRowID, "queued", "", 0)
		}
		return
	}
	if !s.claimConvertTask(rec.ID, task) {
		removeOutputs(outputs)
		return
	}
	if err != nil {
		log.Printf("转为 MP4 失败: %s: %v", rec.FileName, err)
		if store.NormalizeConvertFailureAction(settings.ConvertFailureAction) == store.ConvertFailureFail {
			message := fmt.Sprintf("转为 MP4 失败: %v", err)
			if updateErr := s.st.UpdateRecordingStatus(rec.ID, "failed", err.Error(), 0); updateErr != nil {
				log.Printf("更新录制失败状态失败: %v", updateErr)
			}
			if updateErr := s.st.UpdateQueueTask(taskRowID, "failed", message, finishedAt); updateErr != nil {
				log.Printf("更新转码队列任务失败: %v", updateErr)
			}
			return
		}
		log.Printf("转为 MP4 失败, 发送原始分片: %s: %v", rec.FileName, err)
	}
	var saveErr error
	if converted {
		saveErr = s.st.SetRecordingConverted(rec.ID, outputs)
	} else {
		saveErr = s.st.MarkRecordingReady(rec.ID, outputs)
	}
	if saveErr != nil {
		if converted {
			removeOutputs(outputs)
		}
		if errors.Is(saveErr, store.ErrTelegramAccountDeleted) {
			_ = s.st.UpdateRecordingStatus(rec.ID, "failed", saveErr.Error(), 0)
			_ = s.st.UpdateQueueTask(taskRowID, "failed", saveErr.Error(), finishedAt)
			log.Printf("保存转码结果失败: %s: %v", rec.FileName, saveErr)
			return
		}
		errMsg := "保存转码结果失败: " + saveErr.Error()
		_ = s.st.UpdateRecordingStatus(rec.ID, "pending", errMsg, 0)
		_ = s.st.UpdateQueueTask(taskRowID, "queued", errMsg, 0)
		s.setConvertBlocked(rec.ID, time.Now().Add(convertRetryDelay))
		log.Printf("保存转码结果失败: %v", saveErr)
		return
	}
	if converted && settings.AutoDeleteOriginalAfterConvert {
		for _, file := range rec.Files {
			if err := removeFile(file.Path); err != nil {
				log.Printf("删除原始文件失败: %s: %v", file.Path, err)
			}
		}
	}
	queueStatus := "completed"
	queueMessage := ""
	if err != nil {
		queueStatus = "failed"
		queueMessage = fmt.Sprintf("转为 MP4 失败, 已发送原始分片: %v", err)
	} else if !converted {
		queueStatus = "skipped"
		queueMessage = "未检测到 FFmpeg, 已发送原始分片"
	}
	if err := s.st.UpdateQueueTask(taskRowID, queueStatus, queueMessage, finishedAt); err != nil {
		log.Printf("更新转码队列任务失败: %v", err)
	}
	if _, err := s.ensureStageTask("send", &rec); err != nil {
		log.Printf("创建发送任务失败: %v", err)
	}
	s.triggerSend()
}

func (s *Server) convertRecording(ctx context.Context, rec store.Recording, settings store.Settings) ([]store.RecordingOutput, bool, error) {
	files := rec.Files
	if len(files) == 0 && rec.FilePath != "" {
		files = []store.RecordingFile{{Path: rec.FilePath, Size: rec.FileSize}}
	}
	ffmpegPath, err := ffmpeg.Resolve(ctx, settings.FFmpegPath)
	if err != nil {
		if errors.Is(err, ffmpeg.ErrNotFound) {
			return originalOutputs(files), false, nil
		}
		return originalOutputs(files), false, err
	}
	outDir := filepath.Join(s.dataDir, "converted")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return originalOutputs(files), false, fmt.Errorf("创建 MP4 目录失败: %w", err)
	}
	premium := s.tg.Status(rec.TelegramAccountID).Premium
	mergeEnabled := premium && settings.Premium4GBUpload
	mergeLimit := settings.SingleFileSizeLimitForAccountBytes(premium)
	outputs := make([]store.RecordingOutput, 0, len(files))
	for index := 0; index < len(files); {
		end := index + 1
		groupSize := files[index].Size
		if mergeEnabled && end < len(files) && groupSize+files[end].Size <= mergeLimit {
			groupSize += files[end].Size
			end++
		}
		inputPaths := make([]string, 0, end-index)
		for _, file := range files[index:end] {
			inputPaths = append(inputPaths, file.Path)
		}
		outPath := filepath.Join(outDir, fmt.Sprintf("%d-%03d-%03d.mp4", rec.ID, index+1, end))
		tempFile, err := os.CreateTemp(outDir, fmt.Sprintf(".part-%d-%03d-%03d-*.mp4", rec.ID, index+1, end))
		if err != nil {
			removeOutputs(outputs)
			return originalOutputs(files), false, fmt.Errorf("创建转码临时文件失败: %w", err)
		}
		tempPath := tempFile.Name()
		if err := tempFile.Close(); err != nil {
			_ = os.Remove(tempPath)
			removeOutputs(outputs)
			return originalOutputs(files), false, fmt.Errorf("创建转码临时文件失败: %w", err)
		}
		if err := ffmpeg.ConcatToMP4(ctx, ffmpegPath, inputPaths, tempPath); err != nil {
			_ = os.Remove(tempPath)
			removeOutputs(outputs)
			return originalOutputs(files), false, err
		}
		info, err := os.Stat(tempPath)
		if err != nil {
			_ = os.Remove(tempPath)
			removeOutputs(outputs)
			return originalOutputs(files), false, fmt.Errorf("读取转换结果失败: %w", err)
		}
		if err := finalizeConvertedFile(tempPath, outPath); err != nil {
			_ = os.Remove(tempPath)
			removeOutputs(outputs)
			return originalOutputs(files), false, fmt.Errorf("保存转换结果失败: %w", err)
		}
		outputs = append(outputs, store.RecordingOutput{Path: outPath, Size: info.Size()})
		index = end
	}
	return outputs, true, nil
}

func originalOutputs(files []store.RecordingFile) []store.RecordingOutput {
	outputs := make([]store.RecordingOutput, 0, len(files))
	for _, file := range files {
		outputs = append(outputs, store.RecordingOutput{Path: file.Path, Size: file.Size, Original: true})
	}
	return outputs
}

func removeOutputs(outputs []store.RecordingOutput) {
	for _, output := range outputs {
		if !output.Original {
			_ = removeFile(output.Path)
		}
	}
}

func finalizeConvertedFile(tempPath, outPath string) error {
	file, err := os.OpenFile(tempPath, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, outPath); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(outPath)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func cleanupConvertTempFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, ".part-") && !(strings.HasPrefix(name, ".concat-") && strings.HasSuffix(name, ".txt")) {
			continue
		}
		path := filepath.Join(dir, name)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("删除转码临时文件失败: %s: %v", path, err)
		}
	}
	return nil
}

func cleanupRecordingTempFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			if err := cleanupRecordingTempFiles(path); err != nil {
				log.Printf("清理录制临时文件失败: %s: %v", path, err)
			}
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, ".hls-segment-") || !strings.HasSuffix(name, ".tmp") {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("删除录制临时文件失败: %s: %v", path, err)
		}
	}
	return nil
}

const sendCandidatePageSize = 50

func (s *Server) nextSendRecording(settings store.Settings) (store.Recording, store.Settings, bool, error) {
	afterID := int64(0)
	for {
		recordings, err := s.st.UnfinishedRecordingsAfter(afterID, sendCandidatePageSize)
		if err != nil {
			return store.Recording{}, store.Settings{}, false, err
		}
		if len(recordings) == 0 {
			return store.Recording{}, store.Settings{}, false, nil
		}
		for _, candidate := range recordings {
			afterID = candidate.ID
			effective := s.effectiveSettings(settings, candidate)
			if candidate.Status == "pending" && len(candidate.Outputs) == 0 {
				continue
			}
			if candidate.TelegramAccountID > 0 && candidate.TelegramChat != "" {
				if !s.tg.Status(candidate.TelegramAccountID).Authorized {
					continue
				}
			}
			return candidate, effective, true, nil
		}
		if len(recordings) < sendCandidatePageSize {
			return store.Recording{}, store.Settings{}, false, nil
		}
	}
}

func (s *Server) sendLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.sendWake:
		case <-ticker.C:
		}
		for {
			if s.ctx.Err() != nil {
				return
			}
			settings, err := s.st.GetSettings()
			if err != nil {
				log.Printf("读取设置失败: %v", err)
				break
			}
			limit := settings.MaxSendConcurrency
			if limit > 0 && s.sendTaskCount() >= limit {
				break
			}
			rec, taskSettings, found, err := s.nextSendRecording(settings)
			if err != nil {
				log.Printf("查询待发送录制失败: %v", err)
				break
			}
			if !found {
				break
			}
			if rec.TelegramAccountID <= 0 || rec.TelegramChat == "" {
				msg := "未配置 Telegram 发送目标"
				taskRowID, err := s.ensureStageTask("send", &rec)
				if err != nil {
					log.Printf("创建发送任务失败: %v", err)
					break
				}
				_ = s.st.UpdateRecordingStatus(rec.ID, "failed", msg, 0)
				_ = s.st.UpdateQueueTask(taskRowID, "failed", msg, time.Now().Unix())
				continue
			}
			taskRowID, err := s.ensureStageTask("send", &rec)
			if err != nil {
				log.Printf("创建发送任务失败: %v", err)
				break
			}
			if err := s.st.UpdateRecordingStatus(rec.ID, "uploading", "", 0); err != nil {
				log.Printf("更新发送状态失败: %v", err)
				break
			}
			if err := s.st.UpdateQueueTask(taskRowID, "uploading", "", 0); err != nil {
				log.Printf("更新发送队列任务失败: %v", err)
			}
			rec.Status = "uploading"
			taskCtx, cancel := context.WithCancel(s.ctx)
			task := s.addSendTask(rec, taskRowID, cancel)
			s.triggerQueueUpdate()
			s.wg.Add(1)
			go s.runSendTask(taskCtx, rec, taskRowID, taskSettings, task)
		}
	}
}

func (s *Server) runSendTask(taskCtx context.Context, rec store.Recording, taskRowID int64, settings store.Settings, task *activeTask) {
	defer s.wg.Done()
	defer func() {
		s.removeSendTask(rec.ID, task)
		s.triggerSend()
	}()
	defer s.clearSendProgress(taskRowID, rec.ID, task)
	err := s.sendRecording(taskCtx, rec, settings, taskRowID)
	if taskCtx.Err() != nil || s.taskPaused(task) {
		if s.ctx.Err() != nil && !s.taskPaused(task) {
			_ = s.st.UpdateRecordingStatus(rec.ID, "pending", "", 0)
			_ = s.st.UpdateQueueTask(taskRowID, "queued", "", 0)
		}
		return
	}
	if !s.claimSendTask(rec.ID, task) {
		return
	}
	if err != nil {
		if updateErr := s.st.UpdateRecordingStatus(rec.ID, "failed", err.Error(), 0); updateErr != nil {
			log.Printf("更新发送失败状态失败: %v", updateErr)
		}
		if updateErr := s.st.UpdateQueueTask(taskRowID, "failed", err.Error(), time.Now().Unix()); updateErr != nil {
			log.Printf("更新发送队列任务失败: %v", updateErr)
		}
		return
	}
	now := time.Now().Unix()
	if err := s.st.UpdateRecordingStatus(rec.ID, "sent", "", now); err != nil {
		log.Printf("更新发送完成状态失败: %v", err)
	}
	if err := s.st.UpdateQueueTask(taskRowID, "sent", "", now); err != nil {
		log.Printf("更新发送队列任务失败: %v", err)
	}
	if settings.AutoDeleteConvertedAfterSend {
		for _, output := range rec.Outputs {
			if output.Original {
				continue
			}
			if err := removeFile(output.Path); err != nil {
				log.Printf("删除转码文件失败: %s: %v", output.Path, err)
			}
		}
	}
	if settings.AutoDeleteOriginalAfterSend {
		for _, file := range rec.Files {
			if err := removeFile(file.Path); err != nil {
				log.Printf("删除原始文件失败: %s: %v", file.Path, err)
			}
		}
	}
}

func removeFile(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Server) sendRecording(ctx context.Context, rec store.Recording, settings store.Settings, taskRowID int64) error {
	outputs := rec.Outputs
	if len(outputs) == 0 {
		outputs = originalOutputs(rec.Files)
	}
	sentFiles := 0
	for _, output := range outputs {
		if output.Sent {
			sentFiles++
		}
	}
	totalFiles := len(outputs)
	s.setSendProgress(taskRowID, queueSendProgressDTO{SentFiles: sentFiles, TotalFiles: totalFiles})
	var ffmpegPath string
	if path, err := ffmpeg.Resolve(ctx, settings.FFmpegPath); err == nil {
		ffmpegPath = path
	}
	customVariables := map[string]string{}
	if target, err := s.st.GetTargetByURL(rec.TargetURL); err == nil {
		customVariables = target.CustomVariables
	}
	recordingTime := time.Unix(rec.CreatedAt, 0)
	if rec.CreatedAt <= 0 {
		recordingTime = time.Now()
	}
	for index, output := range outputs {
		if output.Sent {
			continue
		}
		if output.Path == "" {
			return errors.New("发送文件路径为空")
		}
		size := output.Size
		if size <= 0 {
			if info, err := os.Stat(output.Path); err == nil {
				size = info.Size()
			}
		}
		s.setSendProgress(taskRowID, queueSendProgressDTO{
			SentFiles:  sentFiles,
			TotalFiles: totalFiles,
			Total:      size,
		})
		onProgress := func(progress telegram.UploadProgress) {
			s.updateSendProgress(taskRowID, func(current *queueSendProgressDTO) {
				current.Uploaded = progress.Uploaded
				if progress.Total > 0 {
					current.Total = progress.Total
				}
				current.Speed = progress.Speed
			})
		}
		filename := filepath.Base(output.Path)
		caption := templating.Render(settings.DescriptionTemplate, templating.DescriptionVariables(
			recordingTime, rec.Platform, rec.HostName, rec.RoomName, filename, customVariables,
		))
		if strings.EqualFold(filepath.Ext(output.Path), ".mp4") {
			var meta telegram.VideoMeta
			if ffmpegPath != "" {
				if info, err := ffmpeg.ProbeVideo(ctx, ffmpegPath, output.Path); err == nil {
					meta = telegram.VideoMeta{
						Duration: info.Duration,
						Width:    info.Width,
						Height:   info.Height,
					}
				}
			}
			if err := s.tg.SendVideo(ctx, rec.TelegramAccountID, rec.TelegramChat, output.Path, caption, meta, onProgress); err != nil {
				return err
			}
		} else if err := s.tg.SendFile(ctx, rec.TelegramAccountID, rec.TelegramChat, output.Path, caption, onProgress); err != nil {
			return err
		}
		if err := s.st.MarkRecordingOutputSent(rec.ID, index); err != nil {
			return fmt.Errorf("保存文件发送状态失败: %w", err)
		}
		sentFiles++
		s.updateSendProgress(taskRowID, func(current *queueSendProgressDTO) {
			current.SentFiles = sentFiles
		})
	}
	return nil
}

func (s *Server) cleanupLoop() {
	s.runCleanup()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.runCleanup()
		}
	}
}

func (s *Server) runCleanup() {
	settings, err := s.st.GetSettings()
	if err != nil {
		log.Printf("读取设置失败: %v", err)
		return
	}
	days := settings.QueueCleanupDays
	if days < 1 {
		days = 7
	}
	if err := s.st.CleanupQueueHistory(days, time.Now()); err != nil {
		log.Printf("清理已完成队列失败: %v", err)
		return
	}
	s.triggerQueueUpdate()
}
