package services

import (
	"os"
	"runtime"
	"strings"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
)

const defaultServerVersion = "0.2.0"

type ServerService interface {
	GetServerInfo() (*domain.ServerInformation, error)
	FinishWizard() error
	IsWizardCompleted() bool
}

type serverService struct {
	cfg *config.Config
}

func NewServerService(cfg *config.Config) ServerService {
	return &serverService{
		cfg: cfg,
	}
}

func (s *serverService) GetServerInfo() (*domain.ServerInformation, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return nil, err
	}

	version := strings.TrimSpace(os.Getenv("PEQUOD_VERSION"))
	if version == "" {
		version = defaultServerVersion
	}

	if s.cfg.Mutex != nil {
		s.cfg.Mutex.Lock()
		defer s.cfg.Mutex.Unlock()
	}

	providers := enabledOAuthProviderInfos(s.cfg)

	return &domain.ServerInformation{
		ServerID:         s.cfg.ServerID,
		ServerName:       s.cfg.ServerName,
		Hostname:         hostname,
		ServerVersion:    version,
		OperatingSystem:  runtime.GOOS,
		FinishedWizard:   s.cfg.FinishedWizard,
		JellyfinBasePath: s.cfg.JellyfinBasePath,
		RegistrationMode: s.cfg.RegistrationMode,
		OAuthProviders:   providers,
	}, nil
}

func (s *serverService) FinishWizard() error {
	if s.cfg.Mutex != nil {
		s.cfg.Mutex.Lock()
		defer s.cfg.Mutex.Unlock()
	}

	s.cfg.FinishedWizard = true
	return s.cfg.Write()
}

func (s *serverService) IsWizardCompleted() bool {
	if s.cfg.Mutex != nil {
		s.cfg.Mutex.Lock()
		defer s.cfg.Mutex.Unlock()
	}
	return s.cfg.FinishedWizard
}

func enabledOAuthProviderInfos(cfg *config.Config) []domain.OAuthProviderInfo {
	providers := make([]domain.OAuthProviderInfo, 0, 4)
	if cfg == nil {
		return providers
	}
	if cfg.OAuth.Google.Enabled {
		providers = append(providers, domain.OAuthProviderInfo{Name: "google", DisplayName: "Google"})
	}
	if cfg.OAuth.GitHub.Enabled {
		providers = append(providers, domain.OAuthProviderInfo{Name: "github", DisplayName: "GitHub"})
	}
	if cfg.OAuth.Discord.Enabled {
		providers = append(providers, domain.OAuthProviderInfo{Name: "discord", DisplayName: "Discord"})
	}
	if cfg.OAuth.OIDC.Enabled {
		displayName := strings.TrimSpace(cfg.OAuth.OIDC.DisplayName)
		if displayName == "" {
			displayName = "OIDC"
		}
		providers = append(providers, domain.OAuthProviderInfo{Name: "oidc", DisplayName: displayName})
	}
	return providers
}
