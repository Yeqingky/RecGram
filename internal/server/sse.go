package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type queueTaskDynamicDTO struct {
	QueueTaskID  int64                 `json:"queue_task_id"`
	State        string                `json:"state"`
	Status       string                `json:"status"`
	Error        string                `json:"error,omitempty"`
	FileSize     int64                 `json:"file_size,omitempty"`
	FinishedAt   int64                 `json:"finished_at,omitempty"`
	Retryable    bool                  `json:"retryable,omitempty"`
	SendProgress *queueSendProgressDTO `json:"send_progress,omitempty"`
}

type queueDynamicDTO struct {
	Active []queueTaskDynamicDTO `json:"active"`
	Queued []queueTaskDynamicDTO `json:"queued"`
}

type taskQueueEventDTO struct {
	MetaVersion  int64                            `json:"meta_version"`
	Recording    queueDynamicDTO                  `json:"recording"`
	Convert      queueDynamicDTO                  `json:"convert"`
	Send         queueDynamicDTO                  `json:"send"`
	Associations map[string][]queueTaskDynamicDTO `json:"associations"`
}

type queueTaskMetaDTO struct {
	QueueTaskID int64  `json:"queue_task_id"`
	ID          int64  `json:"id"`
	Queue       string `json:"queue"`
	TaskCode    string `json:"task_code"`
	FileName    string `json:"file_name"`
	HostName    string `json:"host_name"`
	RoomName    string `json:"room_name"`
	TargetURL   string `json:"target_url"`
	CreatedAt   int64  `json:"created_at"`
}

type taskQueueMetaStateDTO struct {
	Tasks   []queueTaskMetaDTO `json:"tasks"`
	History map[string][]int64 `json:"history"`
}

type sseBroker struct {
	mu      sync.Mutex
	latest  []byte
	clients map[chan struct{}]struct{}
}

func newSSEBroker() *sseBroker {
	return &sseBroker{clients: make(map[chan struct{}]struct{})}
}

func (b *sseBroker) subscribe() (chan struct{}, []byte, func()) {
	notify := make(chan struct{}, 1)
	b.mu.Lock()
	b.clients[notify] = struct{}{}
	latest := append([]byte(nil), b.latest...)
	b.mu.Unlock()
	return notify, latest, func() {
		b.mu.Lock()
		delete(b.clients, notify)
		b.mu.Unlock()
	}
}

func (b *sseBroker) snapshot() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.latest...)
}

func (b *sseBroker) hasClients() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.clients) > 0
}

func (b *sseBroker) publish(data []byte, force bool) {
	b.mu.Lock()
	if !force && bytes.Equal(b.latest, data) {
		b.mu.Unlock()
		return
	}
	b.latest = append(b.latest[:0], data...)
	for notify := range b.clients {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
	b.mu.Unlock()
}

func (s *Server) eventLoop() {
	targetTicker := time.NewTicker(5 * time.Second)
	defer targetTicker.Stop()
	queueTicker := time.NewTicker(time.Second)
	defer queueTicker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.targetWake:
			s.publishTargets(false)
		case <-s.queueWake:
			s.publishTaskQueue()
		case <-targetTicker.C:
			s.publishTargets(true)
		case <-queueTicker.C:
			s.publishTaskQueueDynamic()
		}
	}
}

func (s *Server) publishTargets(force bool) {
	if !s.targetBroker.hasClients() {
		return
	}
	targets, err := s.buildTargets()
	if err != nil {
		log.Printf("构建监听目标推送失败: %v", err)
		return
	}
	data, err := json.Marshal(targets)
	if err != nil {
		log.Printf("序列化监听目标推送失败: %v", err)
		return
	}
	s.targetBroker.publish(data, force)
}

func (s *Server) publishTaskQueue() {
	if !s.queueBroker.hasClients() {
		return
	}
	queue, err := s.buildTaskQueue()
	if err != nil {
		log.Printf("构建任务队列推送失败: %v", err)
		return
	}
	meta, err := taskQueueMetaSignature(queue)
	if err != nil {
		log.Printf("序列化任务队列元数据失败: %v", err)
		return
	}
	if !bytes.Equal(s.queueMetaSnapshot, meta) {
		s.queueMetaSnapshot = meta
		s.queueMetaVersion++
	}
	activeMeta, err := taskQueueActiveMetaSignature(queue)
	if err != nil {
		log.Printf("序列化任务队列动态元数据失败: %v", err)
	} else {
		s.queueDynamicMetaSnapshot = activeMeta
	}
	event := buildTaskQueueEvent(queue, s.queueMetaVersion)
	data, err := json.Marshal(event)
	if err != nil {
		log.Printf("序列化任务队列推送失败: %v", err)
		return
	}
	if bytes.Equal(s.queueSnapshot, data) {
		return
	}
	s.queueSnapshot = data
	s.queueBroker.publish(data, false)
}

func (s *Server) publishTaskQueueDynamic() {
	if !s.queueBroker.hasClients() {
		return
	}
	queue, err := s.buildTaskQueueDynamic()
	if err != nil {
		log.Printf("构建任务队列动态推送失败: %v", err)
		return
	}
	activeMeta, err := taskQueueActiveMetaSignature(queue)
	if err != nil {
		log.Printf("序列化任务队列动态元数据失败: %v", err)
		return
	}
	if !bytes.Equal(s.queueDynamicMetaSnapshot, activeMeta) {
		s.queueDynamicMetaSnapshot = activeMeta
		s.queueMetaVersion++
	}
	event := buildTaskQueueEvent(queue, s.queueMetaVersion)
	data, err := json.Marshal(event)
	if err != nil {
		log.Printf("序列化任务队列动态推送失败: %v", err)
		return
	}
	if bytes.Equal(s.queueSnapshot, data) {
		return
	}
	s.queueSnapshot = data
	s.queueBroker.publish(data, false)
}

func taskQueueMetaSignature(queue taskQueueDTO) ([]byte, error) {
	metas := make(map[int64]queueTaskMetaDTO)
	collect := func(tasks []queueTaskDTO) {
		for _, task := range tasks {
			metas[task.QueueTaskID] = queueTaskMetaDTO{
				QueueTaskID: task.QueueTaskID,
				ID:          task.ID,
				Queue:       task.Queue,
				TaskCode:    task.TaskCode,
				FileName:    task.FileName,
				HostName:    task.HostName,
				RoomName:    task.RoomName,
				TargetURL:   task.TargetURL,
				CreatedAt:   task.CreatedAt,
			}
		}
	}
	for _, queue := range []queueDTO{queue.Recording, queue.Convert, queue.Send} {
		collect(queue.Active)
		collect(queue.Queued)
		collect(queue.History)
	}
	for _, tasks := range queue.Associations {
		collect(tasks)
	}
	result := make([]queueTaskMetaDTO, 0, len(metas))
	for _, meta := range metas {
		result = append(result, meta)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].QueueTaskID < result[j].QueueTaskID
	})
	history := map[string][]int64{
		"recording": queueHistoryIDs(queue.Recording),
		"convert":   queueHistoryIDs(queue.Convert),
		"send":      queueHistoryIDs(queue.Send),
	}
	return json.Marshal(taskQueueMetaStateDTO{Tasks: result, History: history})
}

func taskQueueActiveMetaSignature(queue taskQueueDTO) ([]byte, error) {
	metas := make(map[int64]queueTaskMetaDTO)
	activeCodes := make(map[string]bool)
	collect := func(tasks []queueTaskDTO) {
		for _, task := range tasks {
			metas[task.QueueTaskID] = queueTaskMetaDTO{
				QueueTaskID: task.QueueTaskID,
				ID:          task.ID,
				Queue:       task.Queue,
				TaskCode:    task.TaskCode,
				FileName:    task.FileName,
				HostName:    task.HostName,
				RoomName:    task.RoomName,
				TargetURL:   task.TargetURL,
				CreatedAt:   task.CreatedAt,
			}
			if task.TaskCode != "" {
				activeCodes[task.TaskCode] = true
			}
		}
	}
	for _, section := range []queueDTO{queue.Recording, queue.Convert, queue.Send} {
		collect(section.Active)
		collect(section.Queued)
	}
	for code, tasks := range queue.Associations {
		if !activeCodes[code] {
			continue
		}
		collect(tasks)
	}
	result := make([]queueTaskMetaDTO, 0, len(metas))
	for _, meta := range metas {
		result = append(result, meta)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].QueueTaskID < result[j].QueueTaskID
	})
	return json.Marshal(result)
}

func queueHistoryIDs(queue queueDTO) []int64 {
	ids := make([]int64, 0, len(queue.History))
	for _, task := range queue.History {
		ids = append(ids, task.QueueTaskID)
	}
	return ids
}

func buildTaskQueueEvent(queue taskQueueDTO, metaVersion int64) taskQueueEventDTO {
	toDynamic := func(task queueTaskDTO) queueTaskDynamicDTO {
		return queueTaskDynamicDTO{
			QueueTaskID:  task.QueueTaskID,
			State:        task.State,
			Status:       task.Status,
			Error:        task.Error,
			FileSize:     task.FileSize,
			FinishedAt:   task.FinishedAt,
			Retryable:    task.Retryable,
			SendProgress: task.SendProgress,
		}
	}
	toSection := func(section queueDTO) queueDynamicDTO {
		convert := func(tasks []queueTaskDTO) []queueTaskDynamicDTO {
			items := make([]queueTaskDynamicDTO, 0, len(tasks))
			for _, task := range tasks {
				items = append(items, toDynamic(task))
			}
			return items
		}
		return queueDynamicDTO{
			Active: convert(section.Active),
			Queued: convert(section.Queued),
		}
	}
	activeCodes := make(map[string]bool)
	for _, section := range []queueDTO{queue.Recording, queue.Convert, queue.Send} {
		for _, task := range append(append([]queueTaskDTO{}, section.Active...), section.Queued...) {
			if task.TaskCode != "" {
				activeCodes[task.TaskCode] = true
			}
		}
	}
	associations := make(map[string][]queueTaskDynamicDTO)
	for code, tasks := range queue.Associations {
		if !activeCodes[code] {
			continue
		}
		items := make([]queueTaskDynamicDTO, 0, len(tasks))
		for _, task := range tasks {
			items = append(items, toDynamic(task))
		}
		associations[code] = items
	}
	return taskQueueEventDTO{
		MetaVersion:  metaVersion,
		Recording:    toSection(queue.Recording),
		Convert:      toSection(queue.Convert),
		Send:         toSection(queue.Send),
		Associations: associations,
	}
}

func (s *Server) streamTargets(c *gin.Context) {
	query := parseTargetQuery(c)
	if query.empty() {
		s.serveSSE(c, s.targetBroker, s.triggerTargetUpdate)
		return
	}
	s.serveSSEWithTransform(c, s.targetBroker, s.triggerTargetUpdate, query.transform)
}

func (s *Server) streamTaskQueue(c *gin.Context) {
	s.serveSSE(c, s.queueBroker, s.triggerQueueUpdate)
}

func (s *Server) serveSSE(c *gin.Context, broker *sseBroker, wake func()) {
	s.serveSSEWithTransform(c, broker, wake, nil)
}

func (s *Server) serveSSEWithTransform(c *gin.Context, broker *sseBroker, wake func(), transform func([]byte) ([]byte, error)) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		writeError(c, http.StatusInternalServerError, errors.New("当前连接不支持 SSE"))
		return
	}
	notify, initial, unsubscribe := broker.subscribe()
	defer unsubscribe()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	flusher.Flush()
	wake()

	var lastSent []byte
	send := func(data []byte) bool {
		if len(data) == 0 {
			return true
		}
		if transform != nil {
			transformed, err := transform(data)
			if err != nil {
				log.Printf("转换 SSE 推送数据失败: %v", err)
				return true
			}
			data = transformed
		}
		if len(data) == 0 || (len(lastSent) > 0 && bytes.Equal(lastSent, data)) {
			return true
		}
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
		lastSent = append(lastSent[:0], data...)
		return true
	}
	if !send(initial) {
		return
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-notify:
			if !send(broker.snapshot()) {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
