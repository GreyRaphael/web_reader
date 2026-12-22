package config

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestParseAllowsOmittedPasswordHash(t *testing.T) {
	clearConfigEnvironment(t)
	workspace := t.TempDir()

	cfg, err := Parse([]string{"--workspace", workspace})
	if err != nil {
		t.Fatalf("expected parse success without password-hash, got: %v", err)
	}
	if cfg.HasExplicitPasswordHash {
		t.Fatal("expected HasExplicitPasswordHash=false")
	}
	if len(cfg.PasswordHash) != 0 {
		t.Fatal("expected empty PasswordHash when omitted")
	}
}

func TestEnsureAndSaveAdminAuthAt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")

	// First run seeds default password with mustChangePassword=true and mode 0600.
	state, err := EnsureAdminAuthAt(path, DefaultAdminPassword)
	if err != nil {
		t.Fatalf("EnsureAdminAuthAt seed: %v", err)
	}
	if !state.Seeded || !state.MustChangePassword {
		t.Fatalf("expected seeded=true mustChange=true, got %+v", state)
	}
	if err := bcrypt.CompareHashAndPassword(state.PasswordHash, []byte(DefaultAdminPassword)); err != nil {
		t.Fatalf("seeded hash mismatch: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat auth.json: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected auth.json mode 0600, got %o", info.Mode().Perm())
	}

	// Reload keeps seeded hash and mustChangePassword=true.
	state2, err := EnsureAdminAuthAt(path, "DifferentPass")
	if err != nil {
		t.Fatalf("EnsureAdminAuthAt reload: %v", err)
	}
	if state2.Seeded || !state2.MustChangePassword {
		t.Fatalf("expected seeded=false mustChange=true, got %+v", state2)
	}

	// Save updated password and verify reload.
	newHash, err := bcrypt.GenerateFromPassword([]byte("UpdatedPass2026"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}
	if err := SaveAdminPasswordAt(path, newHash, false); err != nil {
		t.Fatalf("SaveAdminPasswordAt: %v", err)
	}
	state3, err := EnsureAdminAuthAt(path, DefaultAdminPassword)
	if err != nil {
		t.Fatalf("EnsureAdminAuthAt after save: %v", err)
	}
	if state3.Seeded || state3.MustChangePassword {
		t.Fatalf("expected seeded=false mustChange=false, got %+v", state3)
	}
	if err := bcrypt.CompareHashAndPassword(state3.PasswordHash, []byte("UpdatedPass2026")); err != nil {
		t.Fatalf("updated hash mismatch: %v", err)
	}
}

func TestEnsureAdminAuthAtRejectsCorruptedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureAdminAuthAt(path, DefaultAdminPassword); err == nil {
		t.Fatal("expected error for corrupted auth.json")
	}
}
