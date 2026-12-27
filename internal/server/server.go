package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
)

// Server 聚合录制管理、Telegram 服务与 HTTP API.
type Server struct {
	ctx         context.Context
	cancel      context.CancelFunc
	st          *store.Store
	dataDir     string
	rec         *recorder.Manager
	tg          *telegram.Service
	router      *gin.Engine
	convertWake chan struct{}
	sendWake    chan struct{}
	wg          sync.WaitGroup
	queueSyncMu sync.Mutex

	taskMu         sync.Mutex
	convertTasks   map[int64]activeTask
	sendTasks      map[int64]activeTask
	convertBlocked map[int64]time.Time
}

type activeTask struct {
	recording store.Recording
	taskRowID int64
}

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
		convertTasks:   make(map[int64]activeTask),
		sendTasks:      make(map[int64]activeTask),
		convertBlocked: make(map[int64]time.Time),
	}
	rec, err := recorder.NewManager(recorder.Options{
		OutputDir: filepath.Join(dataDir, "recordings"),
		Interval:  interval,
		OnRecord:  s.handleRecordingEvent,
		NewLive:   bililive.New,
	})
	if err != nil {
		cancel()
		return nil, err
	}
	s.rec = rec
	if settings, err := st.GetSettings(); err == nil {
		if settings.MonitorIntervalSeconds > 0 {
			rec.SetDefaultInterval(time.Duration(settings.MonitorIntervalSeconds) * time.Second)
		}
		rec.SetMaxRecordings(settings.MaxRecordingConcurrency)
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
	s.setupRouter()
	s.wg.Add(3)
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

func (s *Server) triggerConvert() {
	select {
	case s.convertWake <- struct{}{}:
	default:
	}
}

func (s *Server) triggerSend() {
	select {
	case s.sendWake <- struct{}{}:
	default:
	}
}

func (s *Server) triggerQueues() {
	s.triggerConvert()
	s.triggerSend()
}

func (s *Server) handleRecordingEvent(event recorder.RecordingEvent) {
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
	for _, file := range event.Files {
		createdAt := event.CompletedAt.Unix()
		if createdAt == 0 {
			createdAt = time.Now().Unix()
		}
		rec := store.Recording{
			TargetURL:         event.URL,
			LiveID:            event.LiveID,
			Platform:          event.Platform,
			HostName:          event.HostName,
			RoomName:          event.RoomName,
			FilePath:          file.Path,
			FileName:          filepath.Base(file.Path),
			FileSize:          file.Size,
			Status:            status,
			TelegramAccountID: accountID,
			TelegramTargetID:  targetID,
			TelegramChat:      chatID,
			CreatedAt:         createdAt,
		}
		recID, inserted, err := s.st.InsertRecording(rec)
		if err != nil {
			log.Printf("保存录制记录失败: %v", err)
			continue
		}
		if !inserted {
			continue
		}
		rec.ID = recID
		taskID, err := s.ensureRecordingTaskForEvent(rec, createdAt)
		if err != nil {
			log.Printf("保存录制队列任务失败: %v", err)
			continue
		}
		rec.TaskID = taskID
		switch status {
		case "pending":
			settings, err := s.st.GetSettings()
			if err != nil {
				log.Printf("读取设置失败: %v", err)
				continue
			}
			effective := s.effectiveSettings(settings, rec)
			queue := "send"
			if effective.ConvertToMP4 {
				queue = "convert"
			}
			if _, err := s.ensureStageTask(queue, &rec); err != nil {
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
	}
}

func (s *Server) ensureRecordingTaskForEvent(rec store.Recording, finishedAt int64) (int64, error) {
	s.queueSyncMu.Lock()
	defer s.queueSyncMu.Unlock()
	var taskID int64
	task, err := s.st.GetUnfinishedRecordingQueueTaskByURL(rec.TargetURL)
	if err == nil {
		if err := s.st.FinishRecordingQueueTask(task.ID, rec.ID, rec.FileName, rec.FileSize, rec.HostName, rec.RoomName, rec.TargetURL, finishedAt); err != nil {
			return 0, err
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
			Status:      "completed",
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
	other := "send"
	if queue == "send" {
		other = "convert"
	}
	if err := s.st.DeleteUnfinishedQueueTasks(other, rec.ID); err != nil {
		return 0, err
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

func (s *Server) syncPendingStageTasks(settings store.Settings) error {
	recordings, err := s.st.UnfinishedRecordings(500)
	if err != nil {
		return err
	}
	for index := range recordings {
		rec := recordings[index]
		effective := s.effectiveSettings(settings, rec)
		queue := "send"
		if rec.Status == "pending" && effective.ConvertToMP4 {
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

func (s *Server) addConvertTask(rec store.Recording, taskRowID int64) {
	s.taskMu.Lock()
	s.convertTasks[rec.ID] = activeTask{recording: rec, taskRowID: taskRowID}
	s.taskMu.Unlock()
}

func (s *Server) removeConvertTask(id int64) {
	s.taskMu.Lock()
	delete(s.convertTasks, id)
	s.taskMu.Unlock()
}

func (s *Server) convertTaskCount() int {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return len(s.convertTasks)
}

func (s *Server) addSendTask(rec store.Recording, taskRowID int64) {
	s.taskMu.Lock()
	s.sendTasks[rec.ID] = activeTask{recording: rec, taskRowID: taskRowID}
	s.taskMu.Unlock()
}

func (s *Server) removeSendTask(id int64) {
	s.taskMu.Lock()
	delete(s.sendTasks, id)
	s.taskMu.Unlock()
}

func (s *Server) sendTaskCount() int {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	return len(s.sendTasks)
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
				if !effective.ConvertToMP4 {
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
			s.addConvertTask(rec, taskRowID)
			s.clearConvertBlocked(rec.ID)
			s.wg.Add(1)
			go s.runConvertTask(rec, taskRowID, taskSettings)
		}
	}
}

func (s *Server) runConvertTask(rec store.Recording, taskRowID int64, settings store.Settings) {
	defer s.wg.Done()
	defer func() {
		s.removeConvertTask(rec.ID)
		s.triggerConvert()
	}()
	convertedPath, err := s.convertRecording(rec, settings)
	finishedAt := time.Now().Unix()
	if err != nil {
		if s.ctx.Err() != nil {
			_ = s.st.UpdateRecordingStatus(rec.ID, "pending", "", 0)
			_ = s.st.UpdateQueueTask(taskRowID, "queued", "", 0)
			return
		}
		errMsg := fmt.Sprintf("转为 MP4 失败: %v", err)
		if settings.ConvertFailureAction == store.ConvertFailureQueue {
			_ = s.st.UpdateRecordingStatus(rec.ID, "pending", errMsg, 0)
			_ = s.st.UpdateQueueTask(taskRowID, "queued", errMsg, 0)
			s.setConvertBlocked(rec.ID, time.Now().Add(convertRetryDelay))
			return
		}
		log.Printf("转为 MP4 失败, 发送原文件: %s: %s", rec.FileName, errMsg)
		if err := s.st.UpdateQueueTask(taskRowID, "failed", errMsg, finishedAt); err != nil {
			log.Printf("更新转码队列任务失败: %v", err)
		}
		_ = s.st.MarkRecordingReady(rec.ID)
		if _, err := s.ensureStageTask("send", &rec); err != nil {
			log.Printf("创建发送任务失败: %v", err)
		}
		s.triggerSend()
		return
	}
	if err := s.st.SetRecordingConverted(rec.ID, convertedPath); err != nil {
		_ = os.Remove(convertedPath)
		errMsg := "保存转码结果失败: " + err.Error()
		_ = s.st.UpdateRecordingStatus(rec.ID, "pending", errMsg, 0)
		_ = s.st.UpdateQueueTask(taskRowID, "queued", errMsg, 0)
		s.setConvertBlocked(rec.ID, time.Now().Add(convertRetryDelay))
		log.Printf("保存转码结果失败: %v", err)
		return
	}
	if settings.AutoDeleteOriginalAfterConvert && rec.FilePath != "" && rec.FilePath != convertedPath {
		if err := removeFile(rec.FilePath); err != nil {
			log.Printf("删除原始文件失败: %s: %v", rec.FilePath, err)
		}
	}
	if err := s.st.UpdateQueueTask(taskRowID, "completed", "", finishedAt); err != nil {
		log.Printf("更新转码队列任务失败: %v", err)
	}
	if _, err := s.ensureStageTask("send", &rec); err != nil {
		log.Printf("创建发送任务失败: %v", err)
	}
	s.triggerSend()
}

func (s *Server) convertRecording(rec store.Recording, settings store.Settings) (string, error) {
	ffmpegPath, err := ffmpeg.Resolve(s.ctx, settings.FFmpegPath)
	if err != nil {
		return "", err
	}
	outDir := filepath.Join(s.dataDir, "converted")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", fmt.Errorf("创建 MP4 目录失败: %w", err)
	}
	base := strings.TrimSuffix(filepath.Base(rec.FilePath), filepath.Ext(rec.FilePath)) + ".mp4"
	outPath := filepath.Join(outDir, fmt.Sprintf("%d-%s", rec.ID, base))
	if err := ffmpeg.ConvertToMP4(s.ctx, ffmpegPath, rec.FilePath, outPath); err != nil {
		_ = os.Remove(outPath)
		return "", err
	}
	return outPath, nil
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
			recordings, err := s.st.UnfinishedRecordings(50)
			if err != nil {
				log.Printf("查询待发送录制失败: %v", err)
				break
			}
			var rec store.Recording
			var taskSettings store.Settings
			found := false
			for _, candidate := range recordings {
				effective := s.effectiveSettings(settings, candidate)
				if candidate.Status == "pending" && effective.ConvertToMP4 {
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
			status := s.tg.Status(s.ctx, rec.TelegramAccountID)
			if !status.Authorized {
				break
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
			s.addSendTask(rec, taskRowID)
			s.wg.Add(1)
			go s.runSendTask(rec, taskRowID, taskSettings)
		}
	}
}

func (s *Server) runSendTask(rec store.Recording, taskRowID int64, settings store.Settings) {
	defer s.wg.Done()
	defer func() {
		s.removeSendTask(rec.ID)
		s.triggerSend()
	}()
	if err := s.sendRecording(s.ctx, rec, settings); err != nil {
		if s.ctx.Err() != nil {
			_ = s.st.UpdateRecordingStatus(rec.ID, "pending", "", 0)
			_ = s.st.UpdateQueueTask(taskRowID, "queued", "", 0)
			return
		}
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
	if settings.AutoDeleteConvertedAfterSend && rec.ConvertedPath != "" {
		if err := removeFile(rec.ConvertedPath); err != nil {
			log.Printf("删除转码文件失败: %s: %v", rec.ConvertedPath, err)
		}
	}
	if settings.AutoDeleteOriginalAfterSend && rec.FilePath != "" && rec.FilePath != rec.ConvertedPath {
		if err := removeFile(rec.FilePath); err != nil {
			log.Printf("删除原始文件失败: %s: %v", rec.FilePath, err)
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

func (s *Server) sendRecording(ctx context.Context, rec store.Recording, settings store.Settings) error {
	sendPath := rec.FilePath
	if rec.ConvertedPath != "" {
		sendPath = rec.ConvertedPath
	}
	caption := fmt.Sprintf("%s - %s\n%s", rec.HostName, rec.RoomName, filepath.Base(sendPath))
	if strings.EqualFold(filepath.Ext(sendPath), ".mp4") {
		var meta telegram.VideoMeta
		if ffmpegPath, err := ffmpeg.Resolve(ctx, settings.FFmpegPath); err == nil {
			if info, err := ffmpeg.ProbeVideo(ctx, ffmpegPath, sendPath); err == nil {
				meta = telegram.VideoMeta{
					Duration: info.Duration,
					Width:    info.Width,
					Height:   info.Height,
				}
			}
		}
		return s.tg.SendVideo(ctx, rec.TelegramAccountID, rec.TelegramChat, sendPath, caption, meta)
	}
	return s.tg.SendFile(ctx, rec.TelegramAccountID, rec.TelegramChat, sendPath, caption)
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
	}
}
