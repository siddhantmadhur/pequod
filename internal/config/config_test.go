package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/siddhantmadhur/pequod/internal/config"
)

func TestResolvePersistentDirPrecedence(t *testing.T) {
	t.Setenv("PEQUOD_DATA", "/tmp/pequod-dir")
	t.Setenv("PERSISTENT_DATA", "/tmp/persistent-dir")
	if got := config.ResolvePersistentDir(); got != "/tmp/pequod-dir" {
		t.Fatalf("expected PEQUOD_DATA precedence, got %q", got)
	}

	t.Setenv("PEQUOD_DATA", "")
	if got := config.ResolvePersistentDir(); got != "/tmp/persistent-dir" {
		t.Fatalf("expected PERSISTENT_DATA fallback, got %q", got)
	}

	t.Setenv("PERSISTENT_DATA", "")
	if got := config.ResolvePersistentDir(); got != "/data" {
		t.Fatalf("expected /data default, got %q", got)
	}
}

func TestReadInitialDefaults(t *testing.T) {
	tempDir := t.TempDir()
	dataDir := filepath.Join(tempDir, "data")
	t.Setenv("PEQUOD_DATA", dataDir)
	t.Setenv("CACHE_DIR", "")

	var cfg config.Config
	if err := cfg.Read(); err != nil {
		t.Fatalf("unexpected read error: %v", err)
	}

	if cfg.Port != 8080 {
		t.Fatalf("expected Port 8080, got %d", cfg.Port)
	}
	if len(cfg.ServerID) != 32 || strings.Contains(cfg.ServerID, "-") {
		t.Fatalf("expected 32-char hex ServerID, got %q", cfg.ServerID)
	}
	if cfg.ServerName != "Pequod" {
		t.Fatalf("expected ServerName Pequod, got %q", cfg.ServerName)
	}
	if cfg.JellyfinBasePath != "/jellyfin" {
		t.Fatalf("expected JellyfinBasePath /jellyfin, got %q", cfg.JellyfinBasePath)
	}
	if cfg.RegistrationMode != "invite_only" {
		t.Fatalf("expected RegistrationMode invite_only, got %q", cfg.RegistrationMode)
	}
	if cfg.ScanIntervalMinutes != 60 {
		t.Fatalf("expected ScanIntervalMinutes 60, got %d", cfg.ScanIntervalMinutes)
	}
	if len(cfg.SecretKey) != 64 {
		t.Fatalf("expected 64-char hex SecretKey, got %d chars", len(cfg.SecretKey))
	}
	if cfg.CacheDir != filepath.Join(dataDir, "cache") {
		t.Fatalf("expected CacheDir %q, got %q", filepath.Join(dataDir, "cache"), cfg.CacheDir)
	}
	if cfg.Transcoding.HWAccel != "none" || cfg.Transcoding.DefaultPreset != "veryfast" || cfg.Transcoding.IdleTimeoutMinutes != 10 {
		t.Fatalf("unexpected transcoding defaults: %+v", cfg.Transcoding)
	}
	if cfg.Mutex == nil {
		t.Fatal("expected Mutex to be initialized")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "config.toml")); err != nil {
		t.Fatalf("expected config.toml to be created: %v", err)
	}
}

func TestWriteAndReadRoundTrip(t *testing.T) {
	tempDir := t.TempDir()
	dataDir := filepath.Join(tempDir, "data")
	cacheDir := filepath.Join(tempDir, "cache")

	cfg := config.Config{
		Port:                9090,
		ServerID:            "0123456789abcdef0123456789abcdef",
		ServerName:          "Home Media",
		PublicURL:           "https://media.example.com",
		JellyfinBasePath:    "/jf",
		RegistrationMode:    "approval_required",
		ScanIntervalMinutes: 30,
		SecretKey:           strings.Repeat("a", 64),
		FinishedWizard:      true,
		PersistentDir:       dataDir,
		CacheDir:            cacheDir,
		Transcoding: config.TranscodingConfig{
			HWAccel:            "vaapi",
			HWDevice:           "/dev/dri/renderD128",
			DefaultPreset:      "fast",
			IdleTimeoutMinutes: 15,
		},
		OAuth: config.OAuthConfig{
			Google: config.OAuthProviderConfig{
				Enabled:      true,
				ClientID:     "g-id",
				ClientSecret: "g-secret",
				RedirectURL:  "https://media.example.com/api/v1/auth/oauth/google/callback",
			},
			OIDC: config.OIDCProviderConfig{
				Enabled:      true,
				IssuerURL:    "https://auth.example.com",
				ClientID:     "oidc-id",
				ClientSecret: "oidc-secret",
			},
		},
	}

	if err := cfg.Write(); err != nil {
		t.Fatalf("unexpected write error: %v", err)
	}

	var loaded config.Config
	loaded.PersistentDir = dataDir
	if err := loaded.Read(); err != nil {
		t.Fatalf("unexpected read error: %v", err)
	}

	if loaded.Port != 9090 || loaded.ServerID != cfg.ServerID || loaded.ServerName != "Home Media" {
		t.Fatalf("loaded basic config mismatch: %+v", loaded)
	}
	if loaded.PublicURL != "https://media.example.com" || loaded.JellyfinBasePath != "/jf" {
		t.Fatalf("loaded URL/base path mismatch: %+v", loaded)
	}
	if loaded.RegistrationMode != "approval_required" || loaded.ScanIntervalMinutes != 30 || !loaded.FinishedWizard {
		t.Fatalf("loaded mode/scan/wizard mismatch: %+v", loaded)
	}
	if loaded.Transcoding != cfg.Transcoding {
		t.Fatalf("loaded transcoding mismatch: got %+v, want %+v", loaded.Transcoding, cfg.Transcoding)
	}
	if loaded.OAuth.Google != cfg.OAuth.Google {
		t.Fatalf("loaded google oauth mismatch: got %+v, want %+v", loaded.OAuth.Google, cfg.OAuth.Google)
	}
	if loaded.OAuth.OIDC.DisplayName != "OIDC" {
		t.Fatalf("expected OIDC DisplayName default to 'OIDC', got %q", loaded.OAuth.OIDC.DisplayName)
	}
}

func TestReadAutoGeneratesAndPersistsServerID(t *testing.T) {
	tempDir := t.TempDir()
	dataDir := filepath.Join(tempDir, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}

	raw := `port = 8081
server_name = "Custom"
jellyfin_base_path = "jf/"
registration_mode = "invalid_mode"
`
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	var cfg config.Config
	cfg.PersistentDir = dataDir
	if err := cfg.Read(); err != nil {
		t.Fatalf("unexpected read error: %v", err)
	}

	if len(cfg.ServerID) != 32 || strings.Contains(cfg.ServerID, "-") {
		t.Fatalf("expected generated 32-char hex ServerID, got %q", cfg.ServerID)
	}
	if cfg.JellyfinBasePath != "/jf" {
		t.Fatalf("expected normalized JellyfinBasePath '/jf', got %q", cfg.JellyfinBasePath)
	}
	if cfg.RegistrationMode != "invite_only" {
		t.Fatalf("expected fallback RegistrationMode 'invite_only', got %q", cfg.RegistrationMode)
	}

	var reloaded config.Config
	reloaded.PersistentDir = dataDir
	if err := reloaded.Read(); err != nil {
		t.Fatalf("unexpected reload error: %v", err)
	}
	if reloaded.ServerID != cfg.ServerID {
		t.Fatalf("expected ServerID to persist across reloads: got %q, want %q", reloaded.ServerID, cfg.ServerID)
	}
}

func TestReadAutoGeneratesAndPersistsSecretKeyWhenServerIDPresent(t *testing.T) {
	tempDir := t.TempDir()
	dataDir := filepath.Join(tempDir, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}

	raw := `port = 8082
server_id = "0123456789abcdef0123456789abcdef"
server_name = "Custom"
`
	if err := os.WriteFile(filepath.Join(dataDir, "config.toml"), []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	var cfg config.Config
	cfg.PersistentDir = dataDir
	if err := cfg.Read(); err != nil {
		t.Fatalf("unexpected read error: %v", err)
	}

	if len(cfg.SecretKey) != 64 {
		t.Fatalf("expected generated 64-char hex SecretKey, got %d chars", len(cfg.SecretKey))
	}

	var reloaded config.Config
	reloaded.PersistentDir = dataDir
	if err := reloaded.Read(); err != nil {
		t.Fatalf("unexpected reload error: %v", err)
	}
	if reloaded.SecretKey != cfg.SecretKey {
		t.Fatalf("expected SecretKey to persist across reloads: got %q, want %q", reloaded.SecretKey, cfg.SecretKey)
	}
}

func TestNormalizeJellyfinBasePath(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", "/jellyfin"},
		{"/", "/"},
		{"///", "/"},
		{"jellyfin", "/jellyfin"},
		{"/jellyfin/", "/jellyfin"},
		{"jf/", "/jf"},
	}

	for _, tc := range tests {
		cfg := config.Config{JellyfinBasePath: tc.in}
		cfg.ApplyDefaults()
		if cfg.JellyfinBasePath != tc.want {
			t.Errorf("JellyfinBasePath(%q) = %q, want %q", tc.in, cfg.JellyfinBasePath, tc.want)
		}
	}
}
