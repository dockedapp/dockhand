package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/dockedapp/dockhand/internal/api/handlers"
)

func write(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckHealthUsesTheConfiguredPort(t *testing.T) {
	t.Setenv("DOCKHAND_PORT", "")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handlers.Healthz)
	srv := httptest.NewServer(mux)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	cfg := write(t, "config.yaml", fmt.Sprintf("server:\n  port: %d\n", port))

	if code := checkHealth(cfg); code != 0 {
		t.Errorf("port from the file: exit %d, want 0", code)
	}
	t.Setenv("DOCKHAND_PORT", "1")
	if code := checkHealth(cfg); code == 0 {
		t.Error("the environment changes the port, so the file's must not be asked")
	}
	t.Setenv("DOCKHAND_PORT", fmt.Sprint(port))
	if code := checkHealth(filepath.Join(t.TempDir(), "missing.yaml")); code != 0 {
		t.Errorf("port from the environment without a file: exit %d, want 0", code)
	}
	srv.Close()
	if code := checkHealth(cfg); code == 0 {
		t.Error("nothing is listening, but the check passed")
	}
}

func TestCheckHealthFailsOnAnError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	t.Setenv("DOCKHAND_PORT", fmt.Sprint(srv.Listener.Addr().(*net.TCPAddr).Port))
	if code := checkHealth(""); code == 0 {
		t.Error("a 404 passed as healthy")
	}
}

func TestRunningConfigPath(t *testing.T) {
	for cmdline, want := range map[string]string{
		"runner\x00--config\x00/a.yaml\x00":                            "/a.yaml",
		"runner\x00-config=/b.yaml\x00":                                "/b.yaml",
		"/sbin/docker-init\x00--\x00runner\x00--config\x00/c.yaml\x00": "/c.yaml",
		"runner\x00":             "/default.yaml",
		"runner\x00--config\x00": "/default.yaml",
	} {
		if got := runningConfigPath(write(t, "cmdline", cmdline), "/default.yaml"); got != want {
			t.Errorf("%q: got %s, want %s", cmdline, got, want)
		}
	}
	if got := runningConfigPath("/no/such/file", "/default.yaml"); got != "/default.yaml" {
		t.Errorf("no /proc: got %s", got)
	}
}
