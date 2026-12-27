package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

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
	defer s.wg.Done()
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
			s.publishTaskQueue()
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
	data, err := json.Marshal(queue)
	if err != nil {
		log.Printf("序列化任务队列推送失败: %v", err)
		return
	}
	s.queueBroker.publish(data, false)
}

func (s *Server) streamTargets(c *gin.Context) {
	s.serveSSE(c, s.targetBroker, s.triggerTargetUpdate)
}

func (s *Server) streamTaskQueue(c *gin.Context) {
	s.serveSSE(c, s.queueBroker, s.triggerQueueUpdate)
}

func (s *Server) serveSSE(c *gin.Context, broker *sseBroker, wake func()) {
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

	send := func(data []byte) bool {
		if len(data) == 0 {
			return true
		}
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
			return false
		}
		flusher.Flush()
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
