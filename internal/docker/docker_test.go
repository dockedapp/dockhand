package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	testSocket = "/var/run/docker.sock"
	testImage  = "busybox:latest"
)

// Runs against the real Docker on this machine, with containers of its own.
func TestRealDocker(t *testing.T) {
	if os.Getenv("CI") == "" {
		t.Skip("needs Docker; set CI=1 to run it here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dc, err := New(testSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer dc.Close()
	if err := dc.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := dc.PullImage(ctx, testImage); err != nil {
		t.Fatal(err)
	}

	name := fmt.Sprintf("dockhand-test-%d", time.Now().UnixNano())
	body := `{"Image":"` + testImage + `","Cmd":["sh","-c","echo hello; sleep 300"],"Env":["COLOR=blue"],
		"Labels":{"team":"test"},"ExposedPorts":{"80/tcp":{}},
		"HostConfig":{"PortBindings":{"80/tcp":[{"HostIp":"127.0.0.1","HostPort":""}]},"RestartPolicy":{"Name":"unless-stopped"}}}`
	made, err := dc.CreateContainer(ctx, name, json.RawMessage(body))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = dc.RemoveContainer(context.Background(), name, true)
		_ = dc.RemoveContainer(context.Background(), made.ID, true)
	})
	if err := dc.StartContainer(ctx, made.ID); err != nil {
		t.Fatal(err)
	}

	info, err := dc.InspectContainer(ctx, name)
	if err != nil || info == nil {
		t.Fatalf("inspect: %v %v", info, err)
	}
	if info.Name != name || info.State != "running" || info.Labels["team"] != "test" || info.Created == 0 {
		t.Errorf("inspect: %+v", info)
	}
	if len(info.Ports) != 1 || info.Ports[0].HostIP != "127.0.0.1" || info.Ports[0].ContainerPort != "80" ||
		info.Ports[0].Protocol != "tcp" || info.Ports[0].HostPort == "" {
		t.Errorf("ports: %+v", info.Ports)
	}
	if gone, err := dc.InspectContainer(ctx, name+"-missing"); gone != nil || err != nil {
		t.Errorf("a missing container: %v %v", gone, err)
	}

	all, err := dc.ListContainers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, c := range all {
		if c.ID == made.ID {
			listed = c.State == "running" && len(c.RepoDigests) > 0 && c.ImageCreated > 0 && len(c.Ports) == 1 && c.Ports[0].HostIP == "127.0.0.1"
		}
	}
	if !listed {
		t.Errorf("not listed as expected: %+v", all)
	}

	var full struct {
		ID     string `json:"Id"`
		Config struct{ Env []string }
	}
	raw, err := dc.FullInspect(ctx, name)
	if err != nil || json.Unmarshal(raw, &full) != nil || full.ID != made.ID || !contains(full.Config.Env, "COLOR=blue") {
		t.Errorf("full inspect: %v %s", err, raw)
	}
	for what, read := range map[string]func(context.Context) (json.RawMessage, error){"ServerVersion": dc.SystemInfo, "LayersSize": dc.DiskUsage} {
		raw, err := read(ctx)
		var got map[string]any
		if err != nil || json.Unmarshal(raw, &got) != nil || got[what] == nil {
			t.Errorf("no %s: %v %s", what, err, raw)
		}
	}
	if raw, err := dc.ContainerStats(ctx, name); err != nil || !json.Valid(raw) {
		t.Errorf("stats: %v %s", err, raw)
	}
	if lines, err := dc.ContainerLogLines(ctx, name, 10); err != nil || !contains(lines, "hello") {
		t.Errorf("log lines: %v %q", err, lines)
	}
	var streamed []string
	if err := dc.StreamLogs(ctx, name, LogOptions{}, func(s string) { streamed = append(streamed, s) }); err != nil || !contains(streamed, "hello") {
		t.Errorf("streamed logs: %v %q", err, streamed)
	}

	var said []string
	done, err := dc.UpgradeContainer(ctx, name, "docker", func(s string) { said = append(said, s) })
	if err != nil {
		t.Fatalf("upgrade: %v\n%s", err, strings.Join(said, "\n"))
	}
	if done.Strategy != "standalone" || !strings.HasPrefix(done.NewImage, "sha256:") {
		t.Errorf("upgrade: %+v", done)
	}
	after, err := dc.InspectContainer(ctx, name)
	if err != nil || after == nil {
		t.Fatalf("after the upgrade: %v %v", after, err)
	}
	if after.ID == made.ID || after.State != "running" || after.Labels["team"] != "test" || len(after.Ports) != 1 {
		t.Errorf("after the upgrade: %+v", after)
	}
	if old, _ := dc.InspectContainer(ctx, made.ID); old != nil {
		t.Errorf("the old container is still there: %+v", old)
	}
	if err := dc.RestartContainer(ctx, name); err != nil {
		t.Error(err)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
