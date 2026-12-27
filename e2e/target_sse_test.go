package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTargetMutationsPushSSEImmediately(t *testing.T) {
	app := newTestApp(t)
	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer offline.Close()
	targetURL := offline.URL + "/live/target-sse-update.m3u8"

	events, stop := app.sseEvents("/api/events/targets")
	defer stop()
	waitSSE(t, events, 2*time.Second, func(data string) bool {
		return !strings.Contains(data, targetURL)
	})

	var created targetResponse
	app.mustJSON(http.MethodPost, "/api/targets", map[string]string{"url": targetURL}, http.StatusCreated, &created)
	waitSSE(t, events, 2*time.Second, func(data string) bool {
		var targets []targetResponse
		if json.Unmarshal([]byte(data), &targets) != nil {
			return false
		}
		for _, target := range targets {
			if target.URL == targetURL && target.Enabled {
				return true
			}
		}
		return false
	})

	app.mustJSON(http.MethodPatch, "/api/targets/"+itoa(created.ID), map[string]any{"enabled": false}, http.StatusOK, nil)
	waitSSE(t, events, 2*time.Second, func(data string) bool {
		var targets []targetResponse
		if json.Unmarshal([]byte(data), &targets) != nil {
			return false
		}
		for _, target := range targets {
			if target.URL == targetURL && !target.Enabled {
				return true
			}
		}
		return false
	})

	app.mustJSON(http.MethodPut, "/api/targets/"+itoa(created.ID)+"/config", map[string]any{
		"monitor_interval_seconds":           15,
		"auto_delete_original_after_convert": false,
		"auto_delete_converted_after_send":   false,
		"auto_delete_original_after_send":    false,
	}, http.StatusOK, nil)
	waitSSE(t, events, 2*time.Second, func(data string) bool {
		var targets []targetResponse
		if json.Unmarshal([]byte(data), &targets) != nil {
			return false
		}
		for _, target := range targets {
			if target.URL == targetURL && target.MonitorIntervalSeconds != nil && *target.MonitorIntervalSeconds == 15 {
				return true
			}
		}
		return false
	})

	app.mustJSON(http.MethodDelete, "/api/targets/"+itoa(created.ID), nil, http.StatusNoContent, nil)
	waitSSE(t, events, 2*time.Second, func(data string) bool {
		var targets []targetResponse
		if json.Unmarshal([]byte(data), &targets) != nil {
			return false
		}
		for _, target := range targets {
			if target.URL == targetURL {
				return false
			}
		}
		return true
	})
}
