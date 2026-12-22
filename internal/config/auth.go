package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const minBcryptCost = 10

// AuthState holds the persisted administrator password hash and whether
// the user must change it before accessing business APIs.
type AuthState struct {
	PasswordHash       []byte
	MustChangePassword bool
	Seeded             bool
}

type persistedAuth struct {
	PasswordHash       string `json:"passwordHash"`
	MustChangePassword bool   `json:"mustChangePassword"`
	UpdatedAt          string `json:"updatedAt"`
}

func getAuthFilePath() (string, error) {
	appDir, err := getAppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appDir, "auth.json"), nil
}

// EnsureAdminAuth loads persisted admin credentials from auth.json in the
// application config directory, or seeds defaultPassword with
// mustChangePassword=true on first run.
func EnsureAdminAuth(defaultPassword string) (AuthState, error) {
	path, err := getAuthFilePath()
	if err != nil {
		return AuthState{}, fmt.Errorf("resolve auth file path: %w", err)
	}
	return EnsureAdminAuthAt(path, defaultPassword)
}

// EnsureAdminAuthAt loads or seeds admin credentials at the given path.
func EnsureAdminAuthAt(path, defaultPassword string) (AuthState, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		var saved persistedAuth
		if uErr := json.Unmarshal(data, &saved); uErr != nil {
			return AuthState{}, fmt.Errorf("parse auth file %q: %w", path, uErr)
		}
		if saved.PasswordHash == "" {
			return AuthState{}, fmt.Errorf("auth file %q has empty passwordHash", path)
		}
		cost, cErr := bcrypt.Cost([]byte(saved.PasswordHash))
		if cErr != nil {
			return AuthState{}, fmt.Errorf("invalid bcrypt password hash in %q: %w", path, cErr)
		}
		if cost < minBcryptCost {
			return AuthState{}, fmt.Errorf("password hash cost %d in %q is below minimum %d", cost, path, minBcryptCost)
		}
		return AuthState{
			PasswordHash:       []byte(saved.PasswordHash),
			MustChangePassword: saved.MustChangePassword,
			Seeded:             false,
		}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return AuthState{}, fmt.Errorf("read auth file %q: %w", path, err)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(defaultPassword), bcrypt.DefaultCost)
	if err != nil {
		return AuthState{}, fmt.Errorf("hash default admin password: %w", err)
	}
	if err := SaveAdminPasswordAt(path, hash, true); err != nil {
		return AuthState{}, err
	}
	return AuthState{
		PasswordHash:       hash,
		MustChangePassword: true,
		Seeded:             true,
	}, nil
}

// SaveAdminPassword atomically persists the administrator password hash and
// mustChangePassword flag to auth.json in the application config directory.
func SaveAdminPassword(passwordHash []byte, mustChange bool) error {
	path, err := getAuthFilePath()
	if err != nil {
		return fmt.Errorf("resolve auth file path: %w", err)
	}
	return SaveAdminPasswordAt(path, passwordHash, mustChange)
}

// SaveAdminPasswordAt atomically writes persistedAuth to path with mode 0600.
func SaveAdminPasswordAt(path string, passwordHash []byte, mustChange bool) error {
	cost, err := bcrypt.Cost(passwordHash)
	if err != nil {
		return fmt.Errorf("invalid bcrypt password hash: %w", err)
	}
	if cost < minBcryptCost {
		return fmt.Errorf("password hash cost %d is below minimum %d", cost, minBcryptCost)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create auth directory %q: %w", dir, err)
	}

	payload := persistedAuth{
		PasswordHash:       string(passwordHash),
		MustChangePassword: mustChange,
		UpdatedAt:          time.Now().UTC().Format(time.RFC3339),
	}
	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal auth state: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".auth-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp auth file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp auth file: %w", err)
	}
	if _, err := tmp.Write(out); err != nil {
		cleanup()
		return fmt.Errorf("write temp auth file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp auth file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp auth file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace auth file %q: %w", path, err)
	}
	return nil
}
