package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dockedapp/dockhand/internal/config"
)

// checkHealth asks the runner on this machine for /healthz, on the port its
// config file and environment give it. It returns the exit code for Docker.
func checkHealth(configPath string) int {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", config.Port(configPath)))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, resp.Status)
		return 1
	}
	return 0
}

// runningConfigPath finds the config file the container's main process was
// started with, so a changed command is checked on the right port too.
func runningConfigPath(cmdline, fallback string) string {
	data, err := os.ReadFile(cmdline)
	if err != nil {
		return fallback
	}
	args := strings.Split(string(data), "\x00")
	for i, arg := range args {
		name, value, joined := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !strings.HasPrefix(arg, "-") || name != "config" {
			continue
		}
		if joined {
			return value
		}
		if i+1 < len(args) && args[i+1] != "" {
			return args[i+1]
		}
	}
	return fallback
}
