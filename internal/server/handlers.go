package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Yeqingky/RecGram/internal/ffmpeg"
	"github.com/Yeqingky/RecGram/internal/recorder"
	"github.com/Yeqingky/RecGram/internal/store"
	"github.com/Yeqingky/RecGram/internal/telegram"
	"github.com/Yeqingky/RecGram/internal/templating"
)

const passwordKey = "password"

type targetDTO struct {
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
	LastError                      string            `json:"last_error,omitempty"`
	LastStartTime                  int64             `json:"last_start_time,omitempty"`
	LiveID                         string            `json:"live_id,omitempty"`
}

type telegramTargetDTO struct {
	ID        int64  `json:"id"`
	AccountID int64  `json:"account_id"`
	ChatID    string `json:"chat_id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"created_at"`
}

type telegramAccountDTO struct {
	ID          int64               `json:"id"`
	Name        string              `json:"name"`
	Mode        string              `json:"mode"`
	APIID       int                 `json:"api_id"`
	Phone       string              `json:"phone"`
	HasAPIHash  bool                `json:"has_api_hash"`
	HasBotToken bool                `json:"has_bot_token"`
	CreatedAt   int64               `json:"created_at"`
	UpdatedAt   int64               `json:"updated_at"`
	Targets     []telegramTargetDTO `json:"targets"`
	Status      telegram.Status     `json:"status"`
}

type settingsDTO struct {
	MaxRecordingConcurrency        int                    `json:"max_recording_concurrency"`
	MaxConvertConcurrency          int                    `json:"max_convert_concurrency"`
	MaxSendConcurrency             int                    `json:"max_send_concurrency"`
	QueueCleanupDays               int                    `json:"queue_cleanup_days"`
	Premium4GBUpload               bool                   `json:"premium_4gb_upload"`
	SingleFileSizePercent          int                    `json:"single_file_size_percent"`
	MonitorIntervalSeconds         int                    `json:"monitor_interval_seconds"`
	SendTargetDisplayMode          string                 `json:"send_target_display_mode"`
	FFmpegPath                     string                 `json:"ffmpeg_path"`
	ConvertFailureAction           string                 `json:"convert_failure_action"`
	AutoDeleteOriginalAfterConvert bool                   `json:"auto_delete_original_after_convert"`
	AutoDeleteConvertedAfterSend   bool                   `json:"auto_delete_converted_after_send"`
	AutoDeleteOriginalAfterSend    bool                   `json:"auto_delete_original_after_send"`
	FilenameTemplate               string                 `json:"filename_template"`
	DescriptionTemplate            string                 `json:"description_template"`
	CustomVariables                []store.CustomVariable `json:"custom_variables"`
	FFmpegStatus                   string                 `json:"ffmpeg_status"`
	FFmpegAvailable                bool                   `json:"ffmpeg_available"`
	FFmpegResolved                 string                 `json:"ffmpeg_resolved"`
	FFmpegVersion                  string                 `json:"ffmpeg_version,omitempty"`
	FFmpegError                    string                 `json:"ffmpeg_error,omitempty"`
}

type queueSendProgressDTO struct {
	SentFiles  int   `json:"sent_files"`
	TotalFiles int   `json:"total_files"`
	Uploaded   int64 `json:"uploaded"`
	Total      int64 `json:"total"`
	Speed      int64 `json:"speed"`
}

type queueTaskDTO struct {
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
	Error        string                `json:"error,omitempty"`
	FileSize     int64                 `json:"file_size,omitempty"`
	CreatedAt    int64                 `json:"created_at,omitempty"`
	FinishedAt   int64                 `json:"finished_at,omitempty"`
	Retryable    bool                  `json:"retryable,omitempty"`
	SendProgress *queueSendProgressDTO `json:"send_progress,omitempty"`
}

type queueDTO struct {
	Active  []queueTaskDTO `json:"active"`
	Queued  []queueTaskDTO `json:"queued"`
	History []queueTaskDTO `json:"history"`
}

type taskQueueDTO struct {
	Recording    queueDTO                  `json:"recording"`
	Convert      queueDTO                  `json:"convert"`
	Send         queueDTO                  `json:"send"`
	Associations map[string][]queueTaskDTO `json:"associations"`
}

type taskAssociationDTO struct {
	TaskCode string         `json:"task_code"`
	Tasks    []queueTaskDTO `json:"tasks"`
}

func (s *Server) setupRouter() {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	api := r.Group("/api")
	api.POST("/auth/login", s.authLogin)
	api.GET("/auth/status", s.authStatus)
	protected := api.Group("")
	protected.Use(s.requireAuth)
	protected.GET("/events/targets", s.streamTargets)
	protected.GET("/events/task-queue", s.streamTaskQueue)
	protected.GET("/targets", s.listTargets)
	protected.POST("/targets", s.addTarget)
	protected.PATCH("/targets/:id", s.updateTarget)
	protected.PUT("/targets/:id/config", s.updateTargetConfig)
	protected.DELETE("/targets/:id", s.deleteTarget)
	protected.POST("/recordings/:id/retry", s.retryRecording)
	protected.POST("/queue-tasks/:id/pause", s.pauseQueueTask)
	protected.POST("/queue-tasks/:id/resume", s.resumeQueueTask)
	protected.POST("/queue-tasks/:id/retry", s.retryQueueTask)
	protected.DELETE("/queue-tasks/:id", s.deleteQueueTask)
	protected.GET("/task-queue", s.getTaskQueue)
	protected.GET("/task-queue/:code", s.getTaskAssociation)
	protected.GET("/settings", s.getSettings)
	protected.PUT("/settings", s.updateSettings)
	protected.GET("/telegram/accounts", s.listTelegramAccounts)
	protected.POST("/telegram/accounts", s.addTelegramAccount)
	protected.PUT("/telegram/accounts/:id", s.updateTelegramAccount)
	protected.DELETE("/telegram/accounts/:id", s.deleteTelegramAccount)
	protected.POST("/telegram/accounts/:id/refresh", s.refreshTelegramAccount)
	protected.POST("/telegram/accounts/:id/login/start", s.startTelegramLogin)
	protected.POST("/telegram/accounts/:id/login/code", s.submitTelegramCode)
	protected.POST("/telegram/accounts/:id/login/"+passwordKey, s.submitTelegramPassword)
	protected.POST("/telegram/accounts/:id/targets", s.addTelegramTarget)
	protected.DELETE("/telegram/targets/:id", s.deleteTelegramTarget)
	protected.POST("/telegram/targets/:id/test", s.testTelegramTarget)
	r.NoRoute(s.serveWeb)
	s.router = r
}

func (s *Server) buildTargets() ([]targetDTO, error) {
	targets, err := s.st.ListTargets()
	if err != nil {
		return nil, err
	}
	runtimeMap := map[string]recorder.RoomStatus{}
	for _, status := range s.rec.Rooms() {
		runtimeMap[status.URL] = status
	}
	result := make([]targetDTO, 0, len(targets))
	for _, target := range targets {
		status, ok := runtimeMap[target.URL]
		result = append(result, targetToDTO(target, status, ok))
	}
	return result, nil
}

func (s *Server) listTargets(c *gin.Context) {
	result, err := s.buildTargets()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	result = parseTargetQuery(c).apply(result)
	c.JSON(http.StatusOK, result)
}

func (s *Server) addTarget(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	urlStr, err := recorder.NormalizeURL(req.URL)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	settings, err := s.st.GetSettings()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	target, err := s.st.AddTarget(urlStr, true)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(c, http.StatusConflict, recorder.ErrTargetExists)
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	status, err := s.rec.AddTarget(target.URL, true, time.Duration(settings.MonitorIntervalSeconds)*time.Second)
	if err != nil {
		_ = s.st.RemoveTarget(target.ID)
		if errors.Is(err, recorder.ErrTargetExists) {
			writeError(c, http.StatusConflict, err)
			return
		}
		writeError(c, http.StatusBadRequest, err)
		return
	}
	s.triggerTargetUpdate()
	c.JSON(http.StatusCreated, targetToDTO(target, status, true))
}

func (s *Server) updateTarget(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("目标 ID 无效"))
		return
	}
	var req struct {
		Enabled           *bool  `json:"enabled"`
		TelegramAccountID *int64 `json:"telegram_account_id"`
		TelegramTargetID  *int64 `json:"telegram_target_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	target, err := s.st.GetTarget(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("监听目标不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if req.Enabled != nil {
		if _, err := s.rec.SetEnabled(target.URL, *req.Enabled); err != nil {
			if errors.Is(err, recorder.ErrTargetNotFound) {
				writeError(c, http.StatusNotFound, errors.New("监听目标运行实例不存在"))
				return
			}
			writeError(c, http.StatusBadRequest, err)
			return
		}
		target, err = s.st.SetTargetEnabled(id, *req.Enabled)
		if err != nil {
			writeError(c, http.StatusInternalServerError, err)
			return
		}
	}
	if req.TelegramAccountID != nil || req.TelegramTargetID != nil {
		var accountID, targetID int64
		if req.TelegramAccountID != nil {
			accountID = *req.TelegramAccountID
		}
		if req.TelegramTargetID != nil {
			targetID = *req.TelegramTargetID
		}
		if accountID < 0 || targetID < 0 {
			writeError(c, http.StatusBadRequest, errors.New("Telegram 发送目标参数无效"))
			return
		}
		if accountID == 0 || targetID == 0 {
			accountID, targetID = 0, 0
		} else {
			if _, err := s.st.GetTelegramAccount(accountID); err != nil {
				writeError(c, http.StatusBadRequest, errors.New("Telegram 账号不存在"))
				return
			}
			tgTarget, err := s.st.GetTelegramTarget(targetID)
			if err != nil || tgTarget.AccountID != accountID {
				writeError(c, http.StatusBadRequest, errors.New("Telegram 发送目标不属于所选账号"))
				return
			}
		}
		target, err = s.st.SetTargetTelegram(id, accountID, targetID)
		if err != nil {
			writeError(c, http.StatusInternalServerError, err)
			return
		}
	}
	status, ok := s.rec.Room(target.URL)
	s.triggerTargetUpdate()
	c.JSON(http.StatusOK, targetToDTO(target, status, ok))
}

func (s *Server) updateTargetConfig(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("目标 ID 无效"))
		return
	}
	var req struct {
		MonitorIntervalSeconds         int               `json:"monitor_interval_seconds"`
		AutoDeleteOriginalAfterConvert bool              `json:"auto_delete_original_after_convert"`
		AutoDeleteConvertedAfterSend   bool              `json:"auto_delete_converted_after_send"`
		AutoDeleteOriginalAfterSend    bool              `json:"auto_delete_original_after_send"`
		CustomVariables                map[string]string `json:"custom_variables"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	if req.MonitorIntervalSeconds < 1 || req.MonitorIntervalSeconds > 3600 {
		writeError(c, http.StatusBadRequest, errors.New("监听间隔需在 1-3600 秒之间"))
		return
	}
	if req.AutoDeleteOriginalAfterConvert && req.AutoDeleteOriginalAfterSend {
		writeError(c, http.StatusBadRequest, errors.New("已开启转码完成后自动删除原始文件, 不能同时开启发送完成后自动删除原始文件"))
		return
	}
	for key := range req.CustomVariables {
		if !templating.ValidCustomVariableKey(key) {
			writeError(c, http.StatusBadRequest, errors.New("自定义变量名只能包含小写字母"))
			return
		}
	}
	settings, err := s.st.GetSettings()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	var config store.TargetConfig
	if req.MonitorIntervalSeconds != settings.MonitorIntervalSeconds {
		value := req.MonitorIntervalSeconds
		config.MonitorIntervalSeconds = &value
	}
	if req.AutoDeleteOriginalAfterConvert != settings.AutoDeleteOriginalAfterConvert {
		value := req.AutoDeleteOriginalAfterConvert
		config.AutoDeleteOriginalAfterConvert = &value
	}
	if req.AutoDeleteConvertedAfterSend != settings.AutoDeleteConvertedAfterSend {
		value := req.AutoDeleteConvertedAfterSend
		config.AutoDeleteConvertedAfterSend = &value
	}
	if req.AutoDeleteOriginalAfterSend != settings.AutoDeleteOriginalAfterSend {
		value := req.AutoDeleteOriginalAfterSend
		config.AutoDeleteOriginalAfterSend = &value
	}
	if req.CustomVariables != nil {
		config.CustomVariables = req.CustomVariables
	}
	target, err := s.st.SetTargetConfig(id, config)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("监听目标不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.applyMonitorIntervals()
	status, ok := s.rec.Room(target.URL)
	s.triggerTargetUpdate()
	c.JSON(http.StatusOK, targetToDTO(target, status, ok))
}

func (s *Server) deleteTarget(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("目标 ID 无效"))
		return
	}
	target, err := s.st.GetTarget(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("监听目标不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if err := s.rec.RemoveTarget(target.URL); err != nil && !errors.Is(err, recorder.ErrTargetNotFound) {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if err := s.st.RemoveTarget(id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.triggerTargetUpdate()
	s.triggerQueueUpdate()
	c.Status(http.StatusNoContent)
}

func (s *Server) retryRecording(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("记录 ID 无效"))
		return
	}
	var req struct {
		QueueTaskID int64 `json:"queue_task_id"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
			return
		}
	}
	rec, err := s.st.GetRecording(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("录制记录不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	accountID, targetID, chatID, err := s.resolveUploadTarget(rec)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	taskRowID, err := s.st.RetryRecording(id, accountID, targetID, chatID, req.QueueTaskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusBadRequest, errors.New("当前记录状态不支持重试"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	rec.Status = "pending"
	if taskRowID == 0 {
		queue := "send"
		if len(rec.Outputs) == 0 {
			queue = "convert"
		}
		if _, err := s.ensureStageTask(queue, &rec); err != nil {
			log.Printf("创建重试队列任务失败: %v", err)
		}
	} else if len(rec.Outputs) == 0 {
		if _, err := s.ensureStageTask("convert", &rec); err != nil {
			log.Printf("创建重试转码任务失败: %v", err)
		}
	}
	s.clearConvertBlocked(id)
	s.triggerQueues()
	c.JSON(http.StatusOK, gin.H{"status": "pending"})
}

func (s *Server) queueTaskByID(c *gin.Context) (store.QueueHistory, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("任务 ID 无效"))
		return store.QueueHistory{}, false
	}
	task, err := s.st.GetQueueTask(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("任务不存在"))
			return store.QueueHistory{}, false
		}
		writeError(c, http.StatusInternalServerError, err)
		return store.QueueHistory{}, false
	}
	return task, true
}

func (s *Server) pauseQueueTask(c *gin.Context) {
	task, ok := s.queueTaskByID(c)
	if !ok {
		return
	}
	if task.FinishedAt != 0 || (task.Queue != "convert" && task.Queue != "send") {
		writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持暂停"))
		return
	}
	var err error
	switch task.Queue {
	case "convert":
		if task.Status != "converting" {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持暂停"))
			return
		}
		err = s.pauseConvertTask(task.ID)
	case "send":
		if task.Status != "uploading" {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持暂停"))
			return
		}
		err = s.pauseSendTask(task.ID)
	}
	if err != nil {
		if errors.Is(err, errTaskNotActive) {
			writeError(c, http.StatusBadRequest, errors.New("任务未在运行"))
			return
		}
		if errors.Is(err, store.ErrQueueTaskNotActionable) {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持暂停"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.triggerQueueUpdate()
	c.JSON(http.StatusOK, gin.H{"status": "paused"})
}

func (s *Server) resumeQueueTask(c *gin.Context) {
	task, ok := s.queueTaskByID(c)
	if !ok {
		return
	}
	if task.FinishedAt != 0 || task.Status != "paused" || (task.Queue != "convert" && task.Queue != "send") {
		writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持运行"))
		return
	}
	if err := s.st.ResumeQueueTask(task.Queue, task.ID, task.RecordingID); err != nil {
		if errors.Is(err, store.ErrQueueTaskNotActionable) {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持运行"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if task.Queue == "convert" {
		s.triggerConvert()
	} else {
		s.triggerSend()
	}
	c.JSON(http.StatusOK, gin.H{"status": "queued"})
}

func (s *Server) retryQueueTask(c *gin.Context) {
	task, ok := s.queueTaskByID(c)
	if !ok {
		return
	}
	if task.Queue != "convert" || task.Status != "failed" || task.FinishedAt == 0 {
		writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持重试"))
		return
	}
	if s.hasActiveTask(task.RecordingID) {
		writeError(c, http.StatusBadRequest, errors.New("关联任务正在运行"))
		return
	}
	recordingID, err := s.st.RetryConvertTask(task.ID)
	if err != nil {
		if errors.Is(err, store.ErrQueueTaskNotActionable) {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持重试"))
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusBadRequest, errors.New("录制记录不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.clearConvertBlocked(recordingID)
	s.triggerConvert()
	c.JSON(http.StatusOK, gin.H{"status": "queued"})
}

func (s *Server) deleteQueueTask(c *gin.Context) {
	task, ok := s.queueTaskByID(c)
	if !ok {
		return
	}
	if task.Queue != "convert" && task.Queue != "send" {
		writeError(c, http.StatusBadRequest, errors.New("当前任务不支持删除"))
		return
	}
	if err := s.st.DeleteQueueTask(task.ID); err != nil {
		if errors.Is(err, store.ErrQueueTaskNotActionable) {
			writeError(c, http.StatusBadRequest, errors.New("当前任务状态不支持删除"))
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("任务不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.triggerQueueUpdate()
	c.Status(http.StatusNoContent)
}

func (s *Server) resolveUploadTarget(rec store.Recording) (int64, int64, string, error) {
	target, err := s.st.GetTargetByURL(rec.TargetURL)
	if err == nil && target.TelegramAccountID > 0 && target.TelegramTargetID > 0 {
		tgTarget, err := s.st.GetTelegramTarget(target.TelegramTargetID)
		if err == nil && tgTarget.AccountID == target.TelegramAccountID && tgTarget.ChatID != "" {
			return target.TelegramAccountID, target.TelegramTargetID, tgTarget.ChatID, nil
		}
	}
	if rec.TelegramAccountID > 0 && rec.TelegramChat != "" {
		return rec.TelegramAccountID, rec.TelegramTargetID, rec.TelegramChat, nil
	}
	return 0, 0, "", errors.New("监听目标未配置 Telegram 发送目标")
}

func (s *Server) getSettings(c *gin.Context) {
	settings, err := s.st.GetSettings()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, buildSettingsDTO(c.Request.Context(), settings))
}

func (s *Server) updateSettings(c *gin.Context) {
	var req struct {
		MaxRecordingConcurrency        int                     `json:"max_recording_concurrency"`
		MaxConvertConcurrency          int                     `json:"max_convert_concurrency"`
		MaxSendConcurrency             int                     `json:"max_send_concurrency"`
		QueueCleanupDays               int                     `json:"queue_cleanup_days"`
		Premium4GBUpload               bool                    `json:"premium_4gb_upload"`
		SingleFileSizePercent          int                     `json:"single_file_size_percent"`
		MonitorIntervalSeconds         int                     `json:"monitor_interval_seconds"`
		SendTargetDisplayMode          string                  `json:"send_target_display_mode"`
		FFmpegPath                     string                  `json:"ffmpeg_path"`
		ConvertFailureAction           string                  `json:"convert_failure_action"`
		AutoDeleteOriginalAfterConvert bool                    `json:"auto_delete_original_after_convert"`
		AutoDeleteConvertedAfterSend   bool                    `json:"auto_delete_converted_after_send"`
		AutoDeleteOriginalAfterSend    bool                    `json:"auto_delete_original_after_send"`
		FilenameTemplate               *string                 `json:"filename_template"`
		DescriptionTemplate            *string                 `json:"description_template"`
		CustomVariables                *[]store.CustomVariable `json:"custom_variables"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	if req.MaxRecordingConcurrency < 0 || req.MaxRecordingConcurrency > 16 {
		writeError(c, http.StatusBadRequest, errors.New("最大录制并发需在 0-16 之间"))
		return
	}
	if req.MaxConvertConcurrency < 0 || req.MaxConvertConcurrency > 16 {
		writeError(c, http.StatusBadRequest, errors.New("最大转码并发需在 0-16 之间"))
		return
	}
	if req.MaxSendConcurrency < 0 || req.MaxSendConcurrency > 16 {
		writeError(c, http.StatusBadRequest, errors.New("最大发送并发需在 0-16 之间"))
		return
	}
	cleanupDays := req.QueueCleanupDays
	if cleanupDays == 0 {
		cleanupDays = 7
	}
	if cleanupDays < 1 || cleanupDays > 365 {
		writeError(c, http.StatusBadRequest, errors.New("定期清理天数需在 1-365 之间"))
		return
	}
	singleFileSizePercent := req.SingleFileSizePercent
	if singleFileSizePercent == 0 {
		singleFileSizePercent = store.DefaultSingleFileSizePercent
	}
	if singleFileSizePercent < store.MinSingleFileSizePercent || singleFileSizePercent > store.MaxSingleFileSizePercent {
		writeError(c, http.StatusBadRequest, fmt.Errorf("单文件大小百分比需在 %d-%d 之间", store.MinSingleFileSizePercent, store.MaxSingleFileSizePercent))
		return
	}
	monitorInterval := req.MonitorIntervalSeconds
	if monitorInterval == 0 {
		monitorInterval = 30
	}
	if monitorInterval < 1 || monitorInterval > 3600 {
		writeError(c, http.StatusBadRequest, errors.New("监听间隔需在 1-3600 秒之间"))
		return
	}
	targetDisplayMode := strings.TrimSpace(req.SendTargetDisplayMode)
	if targetDisplayMode != "id" {
		targetDisplayMode = "name"
	}
	convertFailureAction := strings.TrimSpace(req.ConvertFailureAction)
	if convertFailureAction != "" &&
		convertFailureAction != store.ConvertFailureSendOriginal &&
		convertFailureAction != store.ConvertFailureFail {
		writeError(c, http.StatusBadRequest, errors.New("转码失败处理无效"))
		return
	}
	convertFailureAction = store.NormalizeConvertFailureAction(convertFailureAction)
	if req.AutoDeleteOriginalAfterConvert && req.AutoDeleteOriginalAfterSend {
		writeError(c, http.StatusBadRequest, errors.New("已开启转码完成后自动删除原始文件, 不能同时开启发送完成后自动删除原始文件"))
		return
	}
	ffmpegPath := strings.TrimSpace(req.FFmpegPath)
	ffmpeg.InvalidateCache()
	if ffmpegPath != "" {
		if _, err := ffmpeg.Resolve(c.Request.Context(), ffmpegPath); err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
		}
	}
	current, err := s.st.GetSettings()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	filenameTemplate := current.FilenameTemplate
	if req.FilenameTemplate != nil {
		filenameTemplate = strings.TrimSpace(*req.FilenameTemplate)
		if filenameTemplate == "" {
			filenameTemplate = templating.DefaultFilenameTemplate
		}
	}
	descriptionTemplate := current.DescriptionTemplate
	if req.DescriptionTemplate != nil {
		descriptionTemplate = *req.DescriptionTemplate
	}
	customVariables := current.CustomVariables
	if req.CustomVariables != nil {
		customVariables, err = normalizeCustomVariables(*req.CustomVariables)
		if err != nil {
			writeError(c, http.StatusBadRequest, err)
			return
		}
	}
	settings := store.Settings{
		MaxRecordingConcurrency:        req.MaxRecordingConcurrency,
		MaxConvertConcurrency:          req.MaxConvertConcurrency,
		MaxSendConcurrency:             req.MaxSendConcurrency,
		QueueCleanupDays:               cleanupDays,
		Premium4GBUpload:               req.Premium4GBUpload,
		SingleFileSizePercent:          singleFileSizePercent,
		MonitorIntervalSeconds:         monitorInterval,
		SendTargetDisplayMode:          targetDisplayMode,
		FFmpegPath:                     ffmpegPath,
		ConvertFailureAction:           convertFailureAction,
		AutoDeleteOriginalAfterConvert: req.AutoDeleteOriginalAfterConvert,
		AutoDeleteConvertedAfterSend:   req.AutoDeleteConvertedAfterSend,
		AutoDeleteOriginalAfterSend:    req.AutoDeleteOriginalAfterSend,
		FilenameTemplate:               filenameTemplate,
		DescriptionTemplate:            descriptionTemplate,
		CustomVariables:                customVariables,
	}
	if err := s.st.SaveSettings(settings); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.rec.SetMaxRecordings(settings.MaxRecordingConcurrency)
	s.rec.SetPartSizeLimit(settings.SingleFileSizeLimitBytes())
	s.rec.SetDefaultInterval(time.Duration(monitorInterval) * time.Second)
	s.rec.SetFilenameTemplate(settings.FilenameTemplate)
	s.applyMonitorIntervals()
	s.triggerQueues()
	s.runCleanup()
	c.JSON(http.StatusOK, buildSettingsDTO(c.Request.Context(), settings))
}

func normalizeCustomVariables(input []store.CustomVariable) ([]store.CustomVariable, error) {
	result := make([]store.CustomVariable, 0, len(input))
	seen := make(map[string]bool)
	for _, item := range input {
		key := strings.TrimSpace(item.Key)
		label := strings.TrimSpace(item.Label)
		if key == "" && label == "" {
			continue
		}
		if !templating.ValidCustomVariableKey(key) {
			return nil, errors.New("自定义变量名只能包含小写字母")
		}
		if label == "" {
			return nil, errors.New("自定义变量显示名称不能为空")
		}
		if seen[key] {
			return nil, errors.New("自定义变量名不能重复")
		}
		seen[key] = true
		result = append(result, store.CustomVariable{Key: key, Label: label})
	}
	return result, nil
}

func buildSettingsDTO(ctx context.Context, settings store.Settings) settingsDTO {
	vars := settings.CustomVariables
	if vars == nil {
		vars = []store.CustomVariable{}
	}
	dto := settingsDTO{
		MaxRecordingConcurrency:        settings.MaxRecordingConcurrency,
		MaxConvertConcurrency:          settings.MaxConvertConcurrency,
		MaxSendConcurrency:             settings.MaxSendConcurrency,
		QueueCleanupDays:               settings.QueueCleanupDays,
		Premium4GBUpload:               settings.Premium4GBUpload,
		SingleFileSizePercent:          settings.SingleFileSizePercent,
		MonitorIntervalSeconds:         settings.MonitorIntervalSeconds,
		SendTargetDisplayMode:          settings.SendTargetDisplayMode,
		FFmpegPath:                     settings.FFmpegPath,
		ConvertFailureAction:           store.NormalizeConvertFailureAction(settings.ConvertFailureAction),
		AutoDeleteOriginalAfterConvert: settings.AutoDeleteOriginalAfterConvert,
		AutoDeleteConvertedAfterSend:   settings.AutoDeleteConvertedAfterSend,
		AutoDeleteOriginalAfterSend:    settings.AutoDeleteOriginalAfterSend,
		FilenameTemplate:               settings.FilenameTemplate,
		DescriptionTemplate:            settings.DescriptionTemplate,
		CustomVariables:                vars,
	}
	if dto.AutoDeleteOriginalAfterConvert {
		dto.AutoDeleteOriginalAfterSend = false
	}
	if dto.SendTargetDisplayMode != "id" {
		dto.SendTargetDisplayMode = "name"
	}
	if dto.MaxRecordingConcurrency < 0 {
		dto.MaxRecordingConcurrency = 0
	}
	if dto.MaxConvertConcurrency < 0 {
		dto.MaxConvertConcurrency = 1
	}
	if dto.MaxSendConcurrency < 0 {
		dto.MaxSendConcurrency = 3
	}
	if dto.QueueCleanupDays < 1 {
		dto.QueueCleanupDays = 7
	}
	if dto.SingleFileSizePercent < store.MinSingleFileSizePercent || dto.SingleFileSizePercent > store.MaxSingleFileSizePercent {
		dto.SingleFileSizePercent = store.DefaultSingleFileSizePercent
	}
	if dto.MonitorIntervalSeconds < 1 {
		dto.MonitorIntervalSeconds = 30
	}
	path, err := ffmpeg.Resolve(ctx, settings.FFmpegPath)
	if err != nil {
		dto.FFmpegError = err.Error()
		if errors.Is(err, ffmpeg.ErrNotFound) {
			dto.FFmpegStatus = "missing"
		} else {
			dto.FFmpegStatus = "error"
		}
		return dto
	}
	dto.FFmpegStatus = "available"
	dto.FFmpegAvailable = true
	dto.FFmpegResolved = path
	if version, err := ffmpeg.Version(ctx, path); err == nil {
		dto.FFmpegVersion = version
	}
	return dto
}

func (s *Server) getTaskQueue(c *gin.Context) {
	queue, err := s.buildTaskQueue()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, queue)
}

func (s *Server) buildTaskQueue() (taskQueueDTO, error) {
	if err := s.syncRecordingQueueTasks(); err != nil {
		return taskQueueDTO{}, err
	}
	if err := s.syncPendingStageTasks(); err != nil {
		return taskQueueDTO{}, err
	}
	recordingQueue, err := s.buildQueue("recording")
	if err != nil {
		return taskQueueDTO{}, err
	}
	convertQueue, err := s.buildQueue("convert")
	if err != nil {
		return taskQueueDTO{}, err
	}
	sendQueue, err := s.buildQueue("send")
	if err != nil {
		return taskQueueDTO{}, err
	}
	associations, err := s.buildQueueAssociations(recordingQueue, convertQueue, sendQueue)
	if err != nil {
		return taskQueueDTO{}, err
	}
	return taskQueueDTO{
		Recording:    recordingQueue,
		Convert:      convertQueue,
		Send:         sendQueue,
		Associations: associations,
	}, nil
}

func (s *Server) buildTaskQueueDynamic() (taskQueueDTO, error) {
	recordingQueue, err := s.buildUnfinishedQueue("recording")
	if err != nil {
		return taskQueueDTO{}, err
	}
	convertQueue, err := s.buildUnfinishedQueue("convert")
	if err != nil {
		return taskQueueDTO{}, err
	}
	sendQueue, err := s.buildUnfinishedQueue("send")
	if err != nil {
		return taskQueueDTO{}, err
	}
	associations, err := s.buildQueueAssociations(recordingQueue, convertQueue, sendQueue)
	if err != nil {
		return taskQueueDTO{}, err
	}
	return taskQueueDTO{
		Recording:    recordingQueue,
		Convert:      convertQueue,
		Send:         sendQueue,
		Associations: associations,
	}, nil
}

func (s *Server) buildQueueAssociations(recordingQueue, convertQueue, sendQueue queueDTO) (map[string][]queueTaskDTO, error) {
	codeSet := make(map[string]bool)
	collectTaskCodes(recordingQueue, codeSet)
	collectTaskCodes(convertQueue, codeSet)
	collectTaskCodes(sendQueue, codeSet)
	codes := make([]string, 0, len(codeSet))
	for code := range codeSet {
		codes = append(codes, code)
	}
	associations := make(map[string][]queueTaskDTO)
	if len(codes) == 0 {
		return associations, nil
	}
	relatedTasks, err := s.st.ListQueueTasksByCodes(codes)
	if err != nil {
		return nil, err
	}
	for _, task := range relatedTasks {
		if task.TaskCode == "" {
			continue
		}
		associations[task.TaskCode] = append(associations[task.TaskCode], s.queueTaskHistoryToDTO(task))
	}
	return associations, nil
}

func collectTaskCodes(queue queueDTO, codes map[string]bool) {
	for _, section := range [][]queueTaskDTO{queue.Active, queue.Queued, queue.History} {
		for _, task := range section {
			if task.TaskCode != "" {
				codes[task.TaskCode] = true
			}
		}
	}
}

func (s *Server) getTaskAssociation(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	root, err := s.st.GetRecordingQueueTaskByCode(code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("任务不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	tasks, err := s.st.ListTaskAssociations(root.ID)
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	result := make([]queueTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		result = append(result, s.queueTaskHistoryToDTO(task))
	}
	c.JSON(http.StatusOK, taskAssociationDTO{
		TaskCode: root.TaskCode,
		Tasks:    result,
	})
}

func (s *Server) buildQueue(queue string) (queueDTO, error) {
	queueData, err := s.buildUnfinishedQueue(queue)
	if err != nil {
		return queueDTO{}, err
	}
	finished, err := s.st.ListFinishedQueueTasks(queue, 200)
	if err != nil {
		return queueDTO{}, err
	}
	history := make([]queueTaskDTO, 0, len(finished))
	for _, task := range finished {
		history = append(history, s.queueTaskHistoryToDTO(task))
	}
	queueData.History = history
	return queueData, nil
}

func (s *Server) buildUnfinishedQueue(queue string) (queueDTO, error) {
	unfinished, err := s.st.ListUnfinishedQueueTasks(queue)
	if err != nil {
		return queueDTO{}, err
	}
	active := make([]queueTaskDTO, 0)
	queued := make([]queueTaskDTO, 0)
	var recordingSizes map[string]int64
	for _, task := range unfinished {
		dto := s.queueTaskHistoryToDTO(task)
		if dto.State != "active" {
			queued = append(queued, dto)
			continue
		}
		if queue == "recording" && s.rec != nil {
			if recordingSizes == nil {
				recordingSizes = make(map[string]int64)
				for _, room := range s.rec.Rooms() {
					if room.Recording {
						recordingSizes[room.URL] = room.RecordingSize
					}
				}
			}
			if size, ok := recordingSizes[task.TargetURL]; ok {
				dto.FileSize = size
			}
		}
		active = append(active, dto)
	}
	return queueDTO{Active: active, Queued: queued}, nil
}

func (s *Server) queueTaskHistoryToDTO(task store.QueueHistory) queueTaskDTO {
	state := queueTaskState(task)
	code := task.TaskCode
	if code == "" && task.Queue != "recording" && task.TaskID > 0 {
		if root, err := s.st.GetQueueTask(task.TaskID); err == nil {
			code = root.TaskCode
		}
	}
	dto := queueTaskDTO{
		Key:         fmt.Sprintf("%s-%d-%s", task.Queue, task.ID, state),
		ID:          task.RecordingID,
		QueueTaskID: task.ID,
		Queue:       task.Queue,
		State:       state,
		TaskCode:    code,
		FileName:    task.FileName,
		HostName:    task.HostName,
		RoomName:    task.RoomName,
		TargetURL:   task.TargetURL,
		Status:      task.Status,
		Error:       task.Message,
		FileSize:    task.FileSize,
		CreatedAt:   task.CreatedAt,
		FinishedAt:  task.FinishedAt,
	}
	if task.Queue == "send" && state == "active" {
		if progress, ok := s.getSendProgress(task.ID); ok {
			dto.SendProgress = &progress
		}
	}
	if task.Queue == "send" && state == "history" &&
		(task.Status == "failed" || task.Status == "skipped") && task.RecordingID > 0 {
		if rec, err := s.st.GetRecording(task.RecordingID); err == nil &&
			(rec.Status == "failed" || rec.Status == "skipped") {
			dto.Retryable = true
		}
	}
	if task.Queue == "convert" && state == "history" && task.Status == "failed" && task.RecordingID > 0 {
		if _, err := s.st.GetRecording(task.RecordingID); err == nil {
			dto.Retryable = true
		}
	}
	return dto
}

func queueTaskState(task store.QueueHistory) string {
	if task.FinishedAt > 0 {
		return "history"
	}
	switch task.Queue {
	case "recording":
		if task.Status == "queued" {
			return "queued"
		}
		return "active"
	case "convert":
		if task.Status == "converting" {
			return "active"
		}
		return "queued"
	case "send":
		if task.Status == "uploading" {
			return "active"
		}
		return "queued"
	default:
		return "queued"
	}
}

func (s *Server) listTelegramAccounts(c *gin.Context) {
	accounts, err := s.st.ListTelegramAccounts()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	targets, err := s.st.ListTelegramTargets()
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	grouped := make(map[int64][]telegramTargetDTO)
	for _, target := range targets {
		if target.Title == "" {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
			title, err := s.tg.ResolveTargetTitle(ctx, target.AccountID, target.ChatID)
			cancel()
			if err == nil && title != "" {
				if err := s.st.SetTelegramTargetTitle(target.ID, title); err == nil {
					target.Title = title
				}
			}
		}
		grouped[target.AccountID] = append(grouped[target.AccountID], telegramTargetDTO{
			ID:        target.ID,
			AccountID: target.AccountID,
			ChatID:    target.ChatID,
			Title:     target.Title,
			CreatedAt: target.CreatedAt,
		})
	}
	result := make([]telegramAccountDTO, 0, len(accounts))
	for _, account := range accounts {
		result = append(result, s.accountToDTO(account, grouped[account.ID]))
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) accountToDTO(account store.TelegramAccount, targets []telegramTargetDTO) telegramAccountDTO {
	if targets == nil {
		targets = make([]telegramTargetDTO, 0)
	}
	return telegramAccountDTO{
		ID:          account.ID,
		Name:        account.Name,
		Mode:        account.Mode,
		APIID:       account.APIID,
		Phone:       account.Phone,
		HasAPIHash:  account.APIHash != "",
		HasBotToken: account.BotToken != "",
		CreatedAt:   account.CreatedAt,
		UpdatedAt:   account.UpdatedAt,
		Targets:     targets,
		Status:      telegram.StatusFromAccount(account),
	}
}

func (s *Server) addTelegramAccount(c *gin.Context) {
	var req struct {
		Name     string `json:"name"`
		Mode     string `json:"mode"`
		APIID    int    `json:"api_id"`
		APIHash  string `json:"api_hash"`
		BotToken string `json:"bot_token"`
		Phone    string `json:"phone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "bot" && mode != "user" {
		writeError(c, http.StatusBadRequest, errors.New("账号类型必须是 bot 或 user"))
		return
	}
	if req.APIID <= 0 {
		writeError(c, http.StatusBadRequest, errors.New("api_id 必须大于 0"))
		return
	}
	apiHash := strings.TrimSpace(req.APIHash)
	if apiHash == "" {
		writeError(c, http.StatusBadRequest, errors.New("api_hash 不能为空"))
		return
	}
	botToken := strings.TrimSpace(req.BotToken)
	phone := strings.TrimSpace(req.Phone)
	if mode == "bot" && botToken == "" {
		writeError(c, http.StatusBadRequest, errors.New("bot_token 不能为空"))
		return
	}
	if mode == "user" && phone == "" {
		writeError(c, http.StatusBadRequest, errors.New("手机号不能为空"))
		return
	}
	account, err := s.st.AddTelegramAccount(store.TelegramAccount{
		Name:     strings.TrimSpace(req.Name),
		Mode:     mode,
		APIID:    req.APIID,
		APIHash:  apiHash,
		BotToken: botToken,
		Phone:    phone,
	})
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if err := s.tg.Configure(account); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, s.accountToDTO(account, nil))
}

func (s *Server) updateTelegramAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("账号 ID 无效"))
		return
	}
	current, err := s.st.GetTelegramAccount(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 账号不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	var req struct {
		Name     string `json:"name"`
		Mode     string `json:"mode"`
		APIID    int    `json:"api_id"`
		APIHash  string `json:"api_hash"`
		BotToken string `json:"bot_token"`
		Phone    string `json:"phone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "bot" && mode != "user" {
		writeError(c, http.StatusBadRequest, errors.New("账号类型必须是 bot 或 user"))
		return
	}
	if req.APIID <= 0 {
		writeError(c, http.StatusBadRequest, errors.New("api_id 必须大于 0"))
		return
	}
	apiHash := strings.TrimSpace(req.APIHash)
	if apiHash == "" {
		apiHash = current.APIHash
	}
	botToken := strings.TrimSpace(req.BotToken)
	if botToken == "" {
		botToken = current.BotToken
	}
	phone := strings.TrimSpace(req.Phone)
	if apiHash == "" {
		writeError(c, http.StatusBadRequest, errors.New("api_hash 不能为空"))
		return
	}
	if mode == "bot" && botToken == "" {
		writeError(c, http.StatusBadRequest, errors.New("bot_token 不能为空"))
		return
	}
	if mode == "user" && phone == "" {
		writeError(c, http.StatusBadRequest, errors.New("手机号不能为空"))
		return
	}
	updated, err := s.st.UpdateTelegramAccount(store.TelegramAccount{
		ID:       id,
		Name:     strings.TrimSpace(req.Name),
		Mode:     mode,
		APIID:    req.APIID,
		APIHash:  apiHash,
		BotToken: botToken,
		Phone:    phone,
	})
	if err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if err := s.tg.Configure(updated); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	targets, _ := s.st.ListTelegramTargets()
	grouped := make([]telegramTargetDTO, 0)
	for _, target := range targets {
		if target.AccountID == id {
			grouped = append(grouped, telegramTargetDTO{
				ID:        target.ID,
				AccountID: target.AccountID,
				ChatID:    target.ChatID,
				Title:     target.Title,
				CreatedAt: target.CreatedAt,
			})
		}
	}
	c.JSON(http.StatusOK, s.accountToDTO(updated, grouped))
}

func (s *Server) deleteTelegramAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("账号 ID 无效"))
		return
	}
	s.tg.RemoveAccount(id)
	if err := s.st.DeleteTelegramAccount(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 账号不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	s.triggerQueues()
	c.Status(http.StatusNoContent)
}

func (s *Server) refreshTelegramAccount(c *gin.Context) {
	accountID, ok := accountIDParam(c)
	if !ok {
		return
	}
	if _, err := s.st.GetTelegramAccount(accountID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 账号不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	status, err := s.tg.RefreshStatus(c.Request.Context(), accountID)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (s *Server) startTelegramLogin(c *gin.Context) {
	accountID, ok := accountIDParam(c)
	if !ok {
		return
	}
	result, err := s.tg.StartLogin(c.Request.Context(), accountID)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if result.State == "ready" {
		s.triggerSend()
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) submitTelegramCode(c *gin.Context) {
	accountID, ok := accountIDParam(c)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		writeError(c, http.StatusBadRequest, errors.New("验证码不能为空"))
		return
	}
	result, err := s.tg.SubmitCode(c.Request.Context(), accountID, req.Code)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if result.State == "ready" {
		s.triggerSend()
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) submitTelegramPassword(c *gin.Context) {
	accountID, ok := accountIDParam(c)
	if !ok {
		return
	}
	var req struct {
		Secret string `json:"secret"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Secret == "" {
		writeError(c, http.StatusBadRequest, errors.New("两步验证密码不能为空"))
		return
	}
	result, err := s.tg.SubmitPassword(c.Request.Context(), accountID, req.Secret)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if result.State == "ready" {
		s.triggerSend()
	}
	c.JSON(http.StatusOK, result)
}

func accountIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("账号 ID 无效"))
		return 0, false
	}
	return id, true
}

func (s *Server) addTelegramTarget(c *gin.Context) {
	accountID, ok := accountIDParam(c)
	if !ok {
		return
	}
	if _, err := s.st.GetTelegramAccount(accountID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 账号不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	var req struct {
		ChatID string `json:"chat_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("请求参数无效"))
		return
	}
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" {
		writeError(c, http.StatusBadRequest, errors.New("目标/会话 ID 不能为空"))
		return
	}
	title := ""
	titleCtx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	if resolved, err := s.tg.ResolveTargetTitle(titleCtx, accountID, chatID); err == nil {
		title = resolved
	}
	cancel()
	target, err := s.st.AddTelegramTarget(accountID, chatID, title)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(c, http.StatusConflict, errors.New("该发送目标已存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusCreated, telegramTargetDTO{
		ID:        target.ID,
		AccountID: target.AccountID,
		ChatID:    target.ChatID,
		Title:     target.Title,
		CreatedAt: target.CreatedAt,
	})
}

func (s *Server) deleteTelegramTarget(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("目标 ID 无效"))
		return
	}
	if err := s.st.DeleteTelegramTarget(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 发送目标不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) testTelegramTarget(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("目标 ID 无效"))
		return
	}
	target, err := s.st.GetTelegramTarget(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(c, http.StatusNotFound, errors.New("Telegram 发送目标不存在"))
			return
		}
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	if err := s.tg.SendText(c.Request.Context(), target.AccountID, target.ChatID, "RecGram 测试消息"); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func cloneStringMap(values map[string]string) map[string]string {
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func targetToDTO(target store.Target, status recorder.RoomStatus, ok bool) targetDTO {
	dto := targetDTO{
		ID:                             target.ID,
		URL:                            target.URL,
		Enabled:                        target.Enabled,
		TelegramAccountID:              target.TelegramAccountID,
		TelegramTargetID:               target.TelegramTargetID,
		MonitorIntervalSeconds:         target.MonitorIntervalSeconds,
		AutoDeleteOriginalAfterConvert: target.AutoDeleteOriginalAfterConvert,
		AutoDeleteConvertedAfterSend:   target.AutoDeleteConvertedAfterSend,
		AutoDeleteOriginalAfterSend:    target.AutoDeleteOriginalAfterSend,
		CustomVariables:                cloneStringMap(target.CustomVariables),
		CreatedAt:                      target.CreatedAt,
	}
	if !ok {
		dto.RoomName = target.URL
		dto.Listening = target.Enabled
		if target.Enabled {
			dto.Initializing = true
			dto.HostName = "初始化中..."
		}
		return dto
	}
	dto.Platform = status.Platform
	dto.HostName = status.HostName
	dto.RoomName = status.RoomName
	dto.Live = status.Status
	dto.Listening = status.Listening
	dto.Recording = status.Recording
	dto.RecordingPreparing = status.RecordingPreparing
	dto.Initializing = status.Initializing
	dto.LastError = status.LastError
	dto.LastStartTime = status.LastStartTime
	dto.LiveID = status.LiveID
	return dto
}

func writeError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"error": err.Error()})
}
