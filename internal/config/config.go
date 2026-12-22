package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const DefaultAdminPassword = "Admin1984"

type Config struct {
	Addr          string
	Workspace     string
	Username      string
	PasswordHash  []byte
	SessionTTL    time.Duration
	MaxTextSize   int64
	MaxUploadSize int64
	SecureCookie  bool
	// HasExplicitPasswordHash is true when --password-hash or
	// WEB_READER_ADMIN_PASSWORD_HASH was explicitly provided.
	HasExplicitPasswordHash bool
}

func Parse(args []string) (Config, error) {
	fs := flag.NewFlagSet("web-reader", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	var cfg Config
	var sessionTTL string
	var maxTextSize string
	var maxUploadSize string
	fs.StringVar(&cfg.Addr, "addr", envOr("WEB_READER_ADDR", "0.0.0.0:8848"), "HTTP listen address")
	fs.StringVar(&cfg.Workspace, "workspace", os.Getenv("WEB_READER_WORKSPACE"), "workspace directory")
	fs.StringVar(&cfg.Username, "admin-user", envOr("WEB_READER_ADMIN_USERNAME", "admin"), "administrator username")
	passwordHash := os.Getenv("WEB_READER_ADMIN_PASSWORD_HASH")
	fs.StringVar(&passwordHash, "password-hash", passwordHash, "administrator bcrypt password hash")
	fs.StringVar(&sessionTTL, "session-ttl", envOr("WEB_READER_SESSION_TTL", "24h"), "session lifetime")
	fs.StringVar(&maxTextSize, "max-text-size", envOr("WEB_READER_MAX_TEXT_SIZE", "10MiB"), "maximum text preview size")
	fs.StringVar(&maxUploadSize, "max-upload-size", envOr("WEB_READER_MAX_UPLOAD_SIZE", "20MiB"), "maximum upload size")
	fs.BoolVar(&cfg.SecureCookie, "secure-cookie", envBool("WEB_READER_SECURE_COOKIE", false), "mark session cookie Secure")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	cfg.Username = strings.TrimSpace(cfg.Username)
	if cfg.Username == "" {
		return Config{}, errors.New("admin username cannot be empty")
	}
	if passwordHash != "" {
		cost, err := bcrypt.Cost([]byte(passwordHash))
		if err != nil {
			return Config{}, fmt.Errorf("invalid bcrypt password hash: %w", err)
		}
		if cost < 10 {
			return Config{}, fmt.Errorf("password hash cost %d is below the required minimum of 10", cost)
		}
		cfg.PasswordHash = []byte(passwordHash)
		cfg.HasExplicitPasswordHash = true
	}

	var err error
	cfg.SessionTTL, err = time.ParseDuration(sessionTTL)
	if err != nil || cfg.SessionTTL <= 0 {
		return Config{}, fmt.Errorf("invalid session TTL %q", sessionTTL)
	}
	cfg.MaxTextSize, err = parseBytesWithCap(maxTextSize, 256<<20)
	if err != nil {
		return Config{}, err
	}
	cfg.MaxUploadSize, err = parseBytesWithCap(maxUploadSize, 256<<20)
	if err != nil {
		return Config{}, err
	}

	if strings.TrimSpace(cfg.Workspace) == "" {
		if saved := LoadSavedWorkspace(); saved != "" {
			cfg.Workspace = saved
		} else {
			cfg.Workspace = "~/workspace"
		}
	}
	resolvedWS, err := ResolveWorkspaceDir(cfg.Workspace)
	if err != nil {
		return Config{}, fmt.Errorf("resolve workspace: %w", err)
	}
	cfg.Workspace = resolvedWS
	return cfg, nil
}

func ExpandTilde(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("path cannot be empty")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

func ResolveWorkspaceDir(p string) (string, error) {
	expanded, err := ExpandTilde(p)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	if _, statErr := os.Stat(root); os.IsNotExist(statErr) {
		if mkdirErr := os.MkdirAll(root, 0755); mkdirErr != nil {
			return "", fmt.Errorf("create workspace directory: %w", mkdirErr)
		}
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	if realRoot == "" {
		return "", errors.New("workspace cannot be empty")
	}
	if IsSensitiveSystemPath(realRoot) {
		return "", fmt.Errorf("workspace %q is a sensitive system directory", realRoot)
	}
	info, err := os.Stat(realRoot)
	if err != nil {
		return "", fmt.Errorf("stat workspace: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("workspace must be a directory")
	}
	return filepath.Clean(realRoot), nil
}

func IsSensitiveSystemPath(p string) bool {
	clean := filepath.Clean(p)
	sensitive := []string{
		"/etc", "/root", "/proc", "/sys", "/dev",
		"/usr", "/bin", "/sbin", "/lib", "/lib64",
		"/boot", "/var", "/run", "/snap",
		"/Windows", `C:\Windows`, `C:\Program Files`,
	}
	for _, s := range sensitive {
		if clean == s || strings.HasPrefix(clean, s+string(filepath.Separator)) {
			return true
		}
	}
	if isSecretFile(clean) {
		return true
	}
	return false
}

func isSecretFile(p string) bool {
	secretNames := []string{".ssh", ".gnupg", ".aws", ".config/systemd", ".config/web-reader"}
	for _, name := range secretNames {
		if strings.HasSuffix(p, string(filepath.Separator)+name) || filepath.Base(p) == name {
			return true
		}
	}
	return false
}

type SavedSettings struct {
	Workspace      string `json:"workspace"`
	EnableTerminal *bool  `json:"enableTerminal,omitempty"`
}

func getAppConfigDir() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		home, hErr := os.UserHomeDir()
		if hErr != nil {
			return "", err
		}
		configDir = filepath.Join(home, ".config")
	}
	appDir := filepath.Join(configDir, "web-reader")
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		return "", err
	}
	return appDir, nil
}

func getSettingsFilePath() (string, error) {
	appDir, err := getAppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appDir, "settings.json"), nil
}

func SaveWorkspaceSetting(workspace string) error {
	file, err := getSettingsFilePath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	var settings map[string]any
	if err == nil {
		_ = json.Unmarshal(data, &settings)
	}
	if settings == nil {
		settings = make(map[string]any)
	}
	settings["workspace"] = workspace
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, out, 0o600)
}

func LoadSavedWorkspace() string {
	file, err := getSettingsFilePath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	var settings SavedSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return ""
	}
	return strings.TrimSpace(settings.Workspace)
}

// LoadSavedTerminalEnabled returns the persisted terminal preference.
// Returns true (default on) when the setting is unset or missing.
func LoadSavedTerminalEnabled() bool {
	file, err := getSettingsFilePath()
	if err != nil {
		return true
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return true
	}
	var settings SavedSettings
	if err := json.Unmarshal(data, &settings); err != nil {
		return true
	}
	if settings.EnableTerminal == nil {
		return true
	}
	return *settings.EnableTerminal
}

// SaveTerminalSetting persists the terminal-enabled preference alongside
// any existing settings.
func SaveTerminalSetting(enabled bool) error {
	file, err := getSettingsFilePath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	var settings map[string]any
	if err == nil {
		_ = json.Unmarshal(data, &settings)
	}
	if settings == nil {
		settings = make(map[string]any)
	}
	settings["enableTerminal"] = enabled
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(file, out, 0o600)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func parseBytes(value string) (int64, error) {
	s := strings.TrimSpace(strings.ToUpper(value))
	multipliers := []struct {
		suffix string
		value  int64
	}{
		{"GIB", 1 << 30}, {"MIB", 1 << 20}, {"KIB", 1 << 10},
		{"GB", 1_000_000_000}, {"MB", 1_000_000}, {"KB", 1_000},
		{"B", 1},
	}
	for _, item := range multipliers {
		if strings.HasSuffix(s, item.suffix) {
			number := strings.TrimSpace(strings.TrimSuffix(s, item.suffix))
			parsed, err := strconv.ParseFloat(number, 64)
			if err != nil {
				return 0, err
			}
			return int64(parsed * float64(item.value)), nil
		}
	}
	return strconv.ParseInt(s, 10, 64)
}

func parseBytesWithCap(value string, cap int64) (int64, error) {
	parsed, err := parseBytes(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid size %q", value)
	}
	if parsed > cap {
		return 0, fmt.Errorf("size %q exceeds the %d byte cap", value, cap)
	}
	return parsed, nil
}
