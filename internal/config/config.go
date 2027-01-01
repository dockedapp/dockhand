package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultPort          = 7777
	defaultSocket        = "/var/run/docker.sock"
	defaultComposeBinary = "docker"
	defaultOpTimeout     = 300
	// Persistent operations run detached from the request context, so they get
	// a longer default timeout — a system update that restarts the Docker daemon
	// (and thereby docked) can otherwise take many minutes to finish.
	defaultPersistentOpTimeout = 3600
	dataDir                    = "/var/lib/dockhand"
	apiKeyFile                 = "/var/lib/dockhand/.api_key"

	// System-update built-in checker bounds.
	defaultSysUpdateRefresh = 6 * time.Hour
	minSysUpdateRefresh     = 15 * time.Minute
)

type Config struct {
	Server     ServerConfig         `yaml:"server"`
	Runner     RunnerConfig         `yaml:"runner"`
	Docker     DockerConfig         `yaml:"docker"`
	Operations map[string]Operation `yaml:"operations"`
	Apps       map[string]App       `yaml:"apps"`
}

// AppOperation is a single runnable operation inside an App.
type AppOperation struct {
	Label      string `yaml:"label"`
	Command    string `yaml:"command"`
	Timeout    int    `yaml:"timeout"`
	WorkingDir string `yaml:"working_dir"`
	// Persistent detaches the command from the HTTP request context so it keeps
	// running (to completion or timeout) even if the client disconnects — e.g.
	// when a system update restarts the Docker daemon that hosts docked. Its
	// real exit code is persisted to history so the caller can reconcile.
	Persistent bool `yaml:"persistent,omitempty"`
}

// App is a named managed service with one or more runnable operations.
type App struct {
	Description       string                  `yaml:"description"`
	CurrentVersion    string                  `yaml:"current_version,omitempty"`
	VersionCommand    string                  `yaml:"version_command,omitempty"`
	VersionSource     *VersionSource          `yaml:"version_source,omitempty"`
	SystemUpdateCheck string                  `yaml:"system_update_check,omitempty"`
	SystemUpdates     *SystemUpdates          `yaml:"system_updates,omitempty"`
	PackageManager    string                  `yaml:"package_manager,omitempty"`
	Operations        map[string]AppOperation `yaml:"operations"`
}

// SystemUpdates configures the built-in OS package update checker for an app.
// Unlike the freeform SystemUpdateCheck command, the built-in checker refreshes
// the package index itself (e.g. runs "apt-get update") so counts don't go stale.
type SystemUpdates struct {
	// Type selects the built-in checker. Only "apt" is supported for now.
	Type string `yaml:"type"`
	// RefreshInterval controls how often the package index is refreshed
	// (e.g. "6h"). Default 6h, minimum 15m.
	RefreshInterval string `yaml:"refresh_interval,omitempty"`
}

// Enabled reports whether the built-in checker is configured with a supported type.
func (su *SystemUpdates) Enabled() bool {
	if su == nil {
		return false
	}
	return strings.ToLower(strings.TrimSpace(su.Type)) == "apt"
}

// RefreshDuration returns the effective refresh interval, applying the default
// (6h) when unset/unparseable and clamping to the minimum (15m).
func (su *SystemUpdates) RefreshDuration() time.Duration {
	if su == nil || strings.TrimSpace(su.RefreshInterval) == "" {
		return defaultSysUpdateRefresh
	}
	d, err := time.ParseDuration(strings.TrimSpace(su.RefreshInterval))
	if err != nil || d <= 0 {
		return defaultSysUpdateRefresh
	}
	if d < minSysUpdateRefresh {
		return minSysUpdateRefresh
	}
	return d
}

// packageManagerCommands maps package manager names to shell commands that
// print the number of upgradable packages to stdout (always exits 0).
var packageManagerCommands = map[string]string{
	"apt":     `apt list --upgradable 2>/dev/null | grep -cF '[upgradable' || true`,
	"apt-get": `apt list --upgradable 2>/dev/null | grep -cF '[upgradable' || true`,
	"yum":     `yum check-update -q 2>/dev/null | grep -c '^[A-Za-z0-9]' || true`,
	"dnf":     `dnf check-update -q 2>/dev/null | grep -c '^[A-Za-z0-9]' || true`,
	"apk":     `apk list --upgradable 2>/dev/null | grep -c '.' || true`,
	"zypper":  `zypper list-updates 2>/dev/null | grep -c '^v' || true`,
	"pacman":  `checkupdates 2>/dev/null | wc -l | tr -d ' '`,
	"pkg":     `pkg upgrade -n 2>/dev/null | grep -c '^\[' || true`,
	"brew":    `brew outdated --quiet 2>/dev/null | wc -l | tr -d ' '`,
}

type ServerConfig struct {
	Port   int    `yaml:"port"`
	APIKey string `yaml:"api_key"`
	TLS    bool   `yaml:"tls"`
}

type RunnerConfig struct {
	Name            string `yaml:"name"`
	URL             string `yaml:"url"` // advertised URL; auto-detected if empty
	DockedURL       string `yaml:"docked_url"`
	EnrollmentToken string `yaml:"enrollment_token"`
}

type DockerConfig struct {
	Enabled       bool   `yaml:"enabled"`
	Socket        string `yaml:"socket"`
	ComposeBinary string `yaml:"compose_binary"`
}

type VersionSource struct {
	Type    string `yaml:"type"`              // "github" or "command"
	Repo    string `yaml:"repo,omitempty"`    // "owner/repo" (github)
	Command string `yaml:"command,omitempty"` // shell command that prints latest version (command)
}

type Operation struct {
	Command        string         `yaml:"command"`
	Description    string         `yaml:"description"`
	Timeout        int            `yaml:"timeout"`
	WorkingDir     string         `yaml:"working_dir"`
	Persistent     bool           `yaml:"persistent,omitempty"`
	CurrentVersion string         `yaml:"current_version,omitempty"`
	VersionCommand string         `yaml:"version_command,omitempty"`
	VersionSource  *VersionSource `yaml:"version_source,omitempty"`
}

// Load reads the config file at path, applies env var overrides, resolves
// the API key (config → env → persisted file → generate), and sets defaults.
func Load(path string) (*Config, error) {
	cfg := defaults()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("reading config: %w", err)
		}
		if err == nil {
			if err := yaml.Unmarshal(data, cfg); err != nil {
				return nil, fmt.Errorf("parsing config: %w", err)
			}
		}
	}

	applyEnvOverrides(cfg)
	applyDefaults(cfg)

	if err := resolveAPIKey(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Port returns the port a runner started with this config file listens on.
// Unlike Load it changes nothing: no API key is generated or saved.
func Port(path string) int {
	cfg := defaults()
	if data, err := os.ReadFile(path); err == nil {
		_ = yaml.Unmarshal(data, cfg)
	}
	applyEnvOverrides(cfg)
	if cfg.Server.Port == 0 {
		return defaultPort
	}
	return cfg.Server.Port
}

func defaults() *Config {
	return &Config{
		Server: ServerConfig{
			Port: defaultPort,
		},
		Runner: RunnerConfig{},
		Docker: DockerConfig{
			Enabled:       true,
			Socket:        defaultSocket,
			ComposeBinary: defaultComposeBinary,
		},
		Operations: map[string]Operation{},
		Apps:       map[string]App{},
	}
}

func applyDefaults(cfg *Config) {
	if cfg.Server.Port == 0 {
		cfg.Server.Port = defaultPort
	}
	if cfg.Docker.Socket == "" {
		cfg.Docker.Socket = defaultSocket
	}
	if cfg.Docker.ComposeBinary == "" {
		cfg.Docker.ComposeBinary = defaultComposeBinary
	}
	if cfg.Runner.Name == "" {
		if hostname, err := os.Hostname(); err == nil {
			cfg.Runner.Name = hostname
		} else {
			cfg.Runner.Name = "dockhand"
		}
	}
	for name, op := range cfg.Operations {
		if op.Timeout == 0 {
			if op.Persistent {
				op.Timeout = defaultPersistentOpTimeout
			} else {
				op.Timeout = defaultOpTimeout
			}
		}
		if op.WorkingDir == "" {
			op.WorkingDir = "/"
		}
		cfg.Operations[name] = op
	}
	for appName, app := range cfg.Apps {
		for opName, op := range app.Operations {
			if op.Timeout == 0 {
				if op.Persistent {
					op.Timeout = defaultPersistentOpTimeout
				} else {
					op.Timeout = defaultOpTimeout
				}
			}
			if op.WorkingDir == "" {
				op.WorkingDir = "/"
			}
			if op.Label == "" {
				op.Label = opName
			}
			app.Operations[opName] = op
		}
		// Always override system_update_check when package_manager is set.
		// This ensures stale configs with old/buggy commands are corrected
		// on upgrade without requiring the user to edit their config.
		if app.PackageManager != "" {
			if cmd, ok := packageManagerCommands[strings.ToLower(app.PackageManager)]; ok {
				app.SystemUpdateCheck = cmd
			}
		}
		// Built-in system_updates checker: validate type and warn on conflicts.
		if app.SystemUpdates != nil {
			if !app.SystemUpdates.Enabled() {
				log.Printf("app %q: unsupported system_updates.type %q (only \"apt\" is supported); ignoring built-in checker", appName, app.SystemUpdates.Type)
			} else if app.SystemUpdateCheck != "" {
				log.Printf("app %q: both system_updates and system_update_check are set; built-in checker wins, ignoring system_update_check", appName)
			}
		}
		cfg.Apps[appName] = app
	}
	migrateOperationsToApps(cfg)
}

// migrateOperationsToApps promotes legacy operations to single-op apps for
// backward compatibility. Only runs when apps is empty and operations is non-empty.
func migrateOperationsToApps(cfg *Config) {
	if len(cfg.Apps) > 0 || len(cfg.Operations) == 0 {
		return
	}
	cfg.Apps = make(map[string]App, len(cfg.Operations))
	for name, op := range cfg.Operations {
		cfg.Apps[name] = App{
			Description:    op.Description,
			CurrentVersion: op.CurrentVersion,
			VersionCommand: op.VersionCommand,
			VersionSource:  op.VersionSource,
			Operations: map[string]AppOperation{
				"run": {
					Label:      "Run",
					Command:    op.Command,
					Timeout:    op.Timeout,
					WorkingDir: op.WorkingDir,
					Persistent: op.Persistent,
				},
			},
		}
	}
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("DOCKHAND_API_KEY"); v != "" {
		cfg.Server.APIKey = v
	}
	if v := os.Getenv("DOCKHAND_PORT"); v != "" {
		if port, err := strconv.Atoi(v); err == nil {
			cfg.Server.Port = port
		}
	}
	if v := os.Getenv("DOCKHAND_NAME"); v != "" {
		cfg.Runner.Name = v
	}
	if v := os.Getenv("DOCKHAND_RUNNER_URL"); v != "" {
		cfg.Runner.URL = v
	}
	if v := os.Getenv("DOCKHAND_DOCKED_URL"); v != "" {
		cfg.Runner.DockedURL = v
	}
	if v := os.Getenv("DOCKHAND_ENROLLMENT_TOKEN"); v != "" {
		cfg.Runner.EnrollmentToken = v
	}
	if v := os.Getenv("DOCKER_HOST"); v != "" {
		cfg.Docker.Socket = v
	}
}

// resolveAPIKey determines the API key via priority chain:
// config file → env var (already applied above) → persisted file → generate new
func resolveAPIKey(cfg *Config) error {
	if cfg.Server.APIKey != "" {
		return nil
	}

	// Try persisted key file
	if data, err := os.ReadFile(apiKeyFile); err == nil {
		key := strings.TrimSpace(string(data))
		if len(key) >= 32 {
			cfg.Server.APIKey = key
			return nil
		}
	}

	// Generate new key
	key, err := generateKey()
	if err != nil {
		return fmt.Errorf("generating api key: %w", err)
	}
	cfg.Server.APIKey = key

	// Persist it
	if err := os.MkdirAll(filepath.Dir(apiKeyFile), 0700); err == nil {
		_ = os.WriteFile(apiKeyFile, []byte(key), 0600)
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("  Generated API key (add to Docked Settings):")
	fmt.Printf("  %s\n", key)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	return nil
}

func generateKey() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// DataDir returns the runtime data directory, creating it if needed.
func DataDir() string {
	_ = os.MkdirAll(dataDir, 0755)
	return dataDir
}

// ClearEnrollmentToken re-reads the config file, removes the enrollment_token
// field, and writes the file back. Uses yaml.Node to preserve comments and
// key ordering.
func ClearEnrollmentToken(path string) error {
	if path == "" {
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading config to clear token: %w", err)
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parsing config to clear token: %w", err)
	}

	// doc is a Document node; its first child is the top-level mapping.
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return fmt.Errorf("unexpected YAML structure")
	}
	topMap := doc.Content[0]
	if topMap.Kind != yaml.MappingNode {
		return fmt.Errorf("expected top-level mapping")
	}

	// Find the "runner" key in the top-level mapping.
	for i := 0; i < len(topMap.Content)-1; i += 2 {
		if topMap.Content[i].Value == "runner" {
			runnerMap := topMap.Content[i+1]
			if runnerMap.Kind != yaml.MappingNode {
				break
			}
			// Find and remove "enrollment_token" from the runner mapping.
			for j := 0; j < len(runnerMap.Content)-1; j += 2 {
				if runnerMap.Content[j].Value == "enrollment_token" {
					// Remove key+value (2 elements)
					runnerMap.Content = append(runnerMap.Content[:j], runnerMap.Content[j+2:]...)
					break
				}
			}
			break
		}
	}

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return fmt.Errorf("marshaling config: %w", err)
	}

	return os.WriteFile(path, out, 0600)
}
