package jellyfin

import (
	"net/http"
	"runtime"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
)

type systemHandler struct {
	deps HandlerDeps
}

func newSystemHandler(deps HandlerDeps) *systemHandler {
	return &systemHandler{deps: deps}
}

func (h *systemHandler) GetPublicSystemInfo(c echo.Context) error {
	serverID := serverIDFromDeps(h.deps)
	serverName := "Pequod"
	if h.deps.Config != nil && h.deps.Config.ServerName != "" {
		serverName = h.deps.Config.ServerName
	}
	osName := runtime.GOOS
	wizardDone := true
	if h.deps.ServerService != nil {
		if info, err := h.deps.ServerService.GetServerInfo(); err == nil && info != nil {
			if info.ServerID != "" {
				serverID = domain.NormalizeUUID(info.ServerID)
			}
			if info.ServerName != "" {
				serverName = info.ServerName
			}
			if info.OperatingSystem != "" {
				osName = info.OperatingSystem
			}
			wizardDone = info.FinishedWizard
		}
	}

	localAddr := ""
	if h.deps.Config != nil && strings.TrimSpace(h.deps.Config.PublicURL) != "" {
		localAddr = strings.TrimRight(h.deps.Config.PublicURL, "/")
	} else if c.Request() != nil && c.Request().Host != "" {
		scheme := "http"
		if c.IsTLS() {
			scheme = "https"
		}
		localAddr = scheme + "://" + c.Request().Host
	}

	return c.JSON(http.StatusOK, PublicSystemInfo{
		LocalAddress:           localAddr,
		ServerName:             serverName,
		Version:                jellyfinProtocolVersion,
		ProductName:            "Jellyfin Server",
		OperatingSystem:        osName,
		Id:                     serverID,
		StartupWizardCompleted: wizardDone,
	})
}

func (h *systemHandler) Ping(c echo.Context) error {
	return c.JSON(http.StatusOK, "Jellyfin Server")
}

func (h *systemHandler) GetSystemInfo(c echo.Context) error {
	serverID := serverIDFromDeps(h.deps)
	serverName := "Pequod"
	port := 8080
	cacheDir := ""
	localAddr := ""
	osName := runtime.GOOS
	wizardDone := true

	if h.deps.Config != nil {
		if h.deps.Config.ServerName != "" {
			serverName = h.deps.Config.ServerName
		}
		if h.deps.Config.Port > 0 {
			port = h.deps.Config.Port
		}
		cacheDir = h.deps.Config.CacheDir
		if strings.TrimSpace(h.deps.Config.PublicURL) != "" {
			localAddr = strings.TrimRight(h.deps.Config.PublicURL, "/")
		}
	}
	if localAddr == "" && c.Request() != nil && c.Request().Host != "" {
		scheme := "http"
		if c.IsTLS() {
			scheme = "https"
		}
		localAddr = scheme + "://" + c.Request().Host
	}
	if h.deps.ServerService != nil {
		if info, err := h.deps.ServerService.GetServerInfo(); err == nil && info != nil {
			if info.ServerID != "" {
				serverID = domain.NormalizeUUID(info.ServerID)
			}
			if info.ServerName != "" {
				serverName = info.ServerName
			}
			if info.OperatingSystem != "" {
				osName = info.OperatingSystem
			}
			wizardDone = info.FinishedWizard
		}
	}

	return c.JSON(http.StatusOK, SystemInfo{
		LocalAddress:           localAddr,
		ServerName:             serverName,
		Version:                jellyfinProtocolVersion,
		ProductName:            "Jellyfin Server",
		OperatingSystem:        osName,
		Id:                     serverID,
		StartupWizardCompleted: wizardDone,
		HasUpdateAvailable:     false,
		CanSelfRestart:         false,
		CanLaunchWebBrowser:    false,
		SupportsLibraryMonitor: true,
		WebSocketPortNumber:    port,
		TranscodingTempPath:    cacheDir,
		CachePath:              cacheDir,
		EncoderLocation:        "System",
		SystemArchitecture:     runtime.GOARCH,
	})
}

func (h *systemHandler) GetBrandingConfiguration(c echo.Context) error {
	return c.JSON(http.StatusOK, BrandingConfiguration{})
}

func (h *systemHandler) GetBrandingCss(c echo.Context) error {
	return c.Blob(http.StatusOK, "text/css; charset=utf-8", []byte(""))
}

func (h *systemHandler) GetQuickConnectEnabled(c echo.Context) error {
	return c.JSON(http.StatusOK, false)
}

func (h *systemHandler) GetLocalizationOptions(c echo.Context) error {
	return c.JSON(http.StatusOK, []LocalizationOption{
		{Name: "English (United States)", Value: "en-US"},
		{Name: "English (United Kingdom)", Value: "en-GB"},
	})
}

func (h *systemHandler) GetDirectoryContents(c echo.Context) error {
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}
	dirPath := strings.TrimSpace(c.QueryParam("path"))
	if dirPath == "" {
		dirPath = "/"
	}
	folders, err := h.deps.LibraryService.ListFolders(dirPath)
	if err != nil {
		return jellyfinError(c, http.StatusBadRequest, err.Error())
	}
	res := make([]FileSystemEntryInfo, 0, len(folders))
	for _, f := range folders {
		res = append(res, FileSystemEntryInfo{
			Name: f.Name,
			Path: f.Path,
			Type: "Directory",
		})
	}
	return c.JSON(http.StatusOK, res)
}
