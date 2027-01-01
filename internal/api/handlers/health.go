package handlers

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"
)

var startTime = time.Now()

// HealthResponse is returned by GET /health.
type HealthResponse struct {
	Status        string `json:"status"`
	Version       string `json:"version"`
	Name          string `json:"name"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	DockerOK      bool   `json:"dockerOk"`
	GoVersion     string `json:"goVersion"`
}

// Healthz handles GET /healthz: the runner itself answers. It says nothing about
// Docker, because restarting the runner does not bring a stopped daemon back.
func Healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// Health handles GET /health.
func Health(version, runnerName string, dockerOK func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(HealthResponse{
			Status:        "ok",
			Version:       version,
			Name:          runnerName,
			UptimeSeconds: int64(time.Since(startTime).Seconds()),
			DockerOK:      dockerOK(),
			GoVersion:     runtime.Version(),
		})
	}
}
