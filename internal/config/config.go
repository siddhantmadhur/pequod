package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	"github.com/google/uuid"
)

type TranscodingConfig struct {
	HWAccel            string `toml:"hw_accel"`             // "none" | "vaapi" | "nvenc" | "qsv" | "videotoolbox"
	HWDevice           string `toml:"hw_device"`            // e.g. "/dev/dri/renderD128"
	DefaultPreset      string `toml:"default_preset"`       // default "veryfast"
	IdleTimeoutMinutes int    `toml:"idle_timeout_minutes"` // default 10
}

type OAuthProviderConfig struct {
	Enabled      bool   `toml:"enabled"`
	ClientID     string `toml:"client_id"`
	ClientSecret string `toml:"client_secret"`
	RedirectURL  string `toml:"redirect_url"`
}

type OIDCProviderConfig struct {
	Enabled      bool   `toml:"enabled"`
	DisplayName  string `toml:"display_name"`
	IssuerURL    string `toml:"issuer_url"`
	ClientID     string `toml:"client_id"`
	ClientSecret string `toml:"client_secret"`
	RedirectURL  string `toml:"redirect_url"`
}

type OAuthConfig struct {
	Google  OAuthProviderConfig `toml:"google"`
	GitHub  OAuthProviderConfig `toml:"github"`
	Discord OAuthProviderConfig `toml:"discord"`
	OIDC    OIDCProviderConfig  `toml:"oidc"`
}

type Config struct {
	Port                int               `toml:"port"`
	ServerID            string            `toml:"server_id"`
	ServerName          string            `toml:"server_name"`
	PublicURL           string            `toml:"public_url"`
	JellyfinBasePath    string            `toml:"jellyfin_base_path"`
	RegistrationMode    string            `toml:"registration_mode"`
	ScanIntervalMinutes int               `toml:"scan_interval_minutes"`
	SecretKey           string            `toml:"secret_key"`
	FinishedWizard      bool              `toml:"finished_wizard"`
	PersistentDir       string            `toml:"persistent_dir"`
	CacheDir            string            `toml:"cache_dir"`
	Transcoding         TranscodingConfig `toml:"transcoding"`
	OAuth               OAuthConfig       `toml:"oauth"`
	Mutex               *sync.Mutex       `toml:"-"`
}

// ResolvePersistentDir resolves the persistent data directory checking
// PEQUOD_DATA, then PERSISTENT_DATA, else "/data".
func ResolvePersistentDir() string {
	if dir := strings.TrimSpace(os.Getenv("PEQUOD_DATA")); dir != "" {
		return dir
	}
	if dir := strings.TrimSpace(os.Getenv("PERSISTENT_DATA")); dir != "" {
		return dir
	}
	return "/data"
}

func generateRandomSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func normalizeJellyfinBasePath(path string) string {
	p := strings.TrimSpace(path)
	if p == "" {
		return "/jellyfin"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p
}

// ApplyDefaults fills any unset or invalid configuration fields with defaults.
func (c *Config) ApplyDefaults() {
	if c.PersistentDir == "" {
		c.PersistentDir = ResolvePersistentDir()
	}
	if c.Port <= 0 {
		c.Port = 8080
	}
	if c.ServerID == "" {
		c.ServerID = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	if c.ServerName == "" {
		c.ServerName = "Pequod"
	}
	c.JellyfinBasePath = normalizeJellyfinBasePath(c.JellyfinBasePath)
	if c.RegistrationMode != "invite_only" && c.RegistrationMode != "approval_required" {
		c.RegistrationMode = "invite_only"
	}
	if c.ScanIntervalMinutes <= 0 {
		c.ScanIntervalMinutes = 60
	}
	if strings.TrimSpace(c.SecretKey) == "" {
		if secret, err := generateRandomSecret(); err == nil {
			c.SecretKey = secret
		}
	}
	if c.CacheDir == "" {
		if envCache := strings.TrimSpace(os.Getenv("CACHE_DIR")); envCache != "" {
			c.CacheDir = envCache
		} else {
			c.CacheDir = filepath.Join(c.PersistentDir, "cache")
		}
	}
	if c.Transcoding.HWAccel == "" {
		c.Transcoding.HWAccel = "none"
	}
	if c.Transcoding.DefaultPreset == "" {
		c.Transcoding.DefaultPreset = "veryfast"
	}
	if c.Transcoding.IdleTimeoutMinutes <= 0 {
		c.Transcoding.IdleTimeoutMinutes = 10
	}
	if c.OAuth.OIDC.Enabled && c.OAuth.OIDC.DisplayName == "" {
		c.OAuth.OIDC.DisplayName = "OIDC"
	}
	if c.Mutex == nil {
		c.Mutex = &sync.Mutex{}
	}
}

func (c *Config) Write() error {
	if c.PersistentDir == "" {
		c.PersistentDir = ResolvePersistentDir()
	}

	if err := os.MkdirAll(c.PersistentDir, 0755); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(c.PersistentDir, "config.toml"))
	if err != nil {
		return err
	}
	defer f.Close()
	return toml.NewEncoder(f).Encode(c)
}

func (c *Config) Read() error {
	if c.PersistentDir == "" {
		c.PersistentDir = ResolvePersistentDir()
	}

	configFilePath := filepath.Join(c.PersistentDir, "config.toml")
	file, err := os.ReadFile(configFilePath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		defaultConfig := Config{
			PersistentDir: c.PersistentDir,
			Mutex:         &sync.Mutex{},
		}
		defaultConfig.ApplyDefaults()
		if err := defaultConfig.Write(); err != nil {
			return err
		}
		*c = defaultConfig
		return nil
	}

	if err := toml.Unmarshal(file, c); err != nil {
		return err
	}

	missingServerID := strings.TrimSpace(c.ServerID) == ""
	missingSecret := strings.TrimSpace(c.SecretKey) == ""
	c.ApplyDefaults()
	if missingServerID || missingSecret {
		if err := c.Write(); err != nil {
			return err
		}
	}
	return nil
}
