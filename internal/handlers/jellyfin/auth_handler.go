package jellyfin

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

type authHandler struct {
	deps HandlerDeps
}

func newAuthHandler(deps HandlerDeps) *authHandler {
	return &authHandler{deps: deps}
}

type authenticateByNameRequest struct {
	Username string `json:"Username"`
	Pw       string `json:"Pw"`
	Password string `json:"Password"`
}

func (h *authHandler) GetPublicUsers(c echo.Context) error {
	return c.JSON(http.StatusOK, []UserDto{})
}

func (h *authHandler) AuthenticateByName(c echo.Context) error {
	if h.deps.AuthService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "auth service unavailable")
	}

	var req authenticateByNameRequest
	if err := c.Bind(&req); err != nil {
		return jellyfinError(c, http.StatusBadRequest, "invalid request body")
	}

	pw := req.Pw
	if pw == "" {
		pw = req.Password
	}

	_, meta := middleware.ExtractJellyfinAuth(c)
	if meta.Client == "" && meta.Device == "" && meta.DeviceID == "" {
		if raw := c.Request().Header.Get("Authorization"); raw != "" {
			meta = middleware.ParseMediaBrowserHeader(raw)
		} else if raw := c.Request().Header.Get("X-Emby-Authorization"); raw != "" {
			meta = middleware.ParseMediaBrowserHeader(raw)
		}
	}

	client := strings.TrimSpace(meta.Client)
	if client == "" {
		client = "Jellyfin Client"
	}
	device := strings.TrimSpace(meta.Device)
	if device == "" {
		device = "Unknown Device"
	}
	deviceID := strings.TrimSpace(meta.DeviceID)
	if deviceID == "" {
		deviceID = domain.NewUUID()
	}
	version := strings.TrimSpace(meta.Version)
	if version == "" {
		version = "1.0.0"
	}

	user, session, accessToken, err := h.deps.AuthService.AuthenticateJellyfin(
		c.Request().Context(),
		req.Username,
		pw,
		deviceID,
		device,
		client,
		version,
		c.RealIP(),
	)
	if err != nil {
		if errors.Is(err, domain.ErrAccountDisabled) || errors.Is(err, domain.ErrAccountPendingApproval) {
			return jellyfinError(c, http.StatusForbidden, err.Error())
		}
		return jellyfinError(c, http.StatusUnauthorized, "Invalid username or app password")
	}

	serverID := serverIDFromDeps(h.deps)
	return c.JSON(http.StatusOK, AuthenticationResult{
		User:        mapUserToDto(user, serverID),
		SessionInfo: mapSessionToDto(session, user, serverID),
		AccessToken: accessToken,
		ServerId:    serverID,
	})
}

func (h *authHandler) GetCurrentUser(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	return c.JSON(http.StatusOK, mapUserToDto(user, serverIDFromDeps(h.deps)))
}

func (h *authHandler) GetUserByID(c echo.Context) error {
	currentUser := middleware.JellyfinUser(c)
	if currentUser == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	targetUUID := domain.NormalizeUUID(c.Param("userId"))
	if targetUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid user id")
	}

	serverID := serverIDFromDeps(h.deps)
	if targetUUID == domain.NormalizeUUID(currentUser.UUID) {
		return c.JSON(http.StatusOK, mapUserToDto(currentUser, serverID))
	}

	if !currentUser.IsAdmin() {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.UserService == nil {
		return jellyfinError(c, http.StatusNotFound, "user not found")
	}

	target, err := h.deps.UserService.GetByUUID(c.Request().Context(), targetUUID)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, mapUserToDto(target, serverID))
}

func (h *authHandler) Logout(c echo.Context) error {
	session := middleware.JellyfinSession(c)
	if session != nil && h.deps.AuthService != nil {
		if err := h.deps.AuthService.Logout(c.Request().Context(), session.ID); err != nil {
			return handleServiceError(c, err)
		}
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *authHandler) PostCapabilities(c echo.Context) error {
	return c.NoContent(http.StatusNoContent)
}

func (h *authHandler) GetSessions(c echo.Context) error {
	currentUser := middleware.JellyfinUser(c)
	if currentUser == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.UserService == nil {
		return c.JSON(http.StatusOK, []SessionInfoDto{})
	}

	sessions, err := h.deps.UserService.ListActiveJellyfinSessions(c.Request().Context())
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	userCache := map[int64]*domain.User{
		currentUser.ID: currentUser,
	}

	out := make([]SessionInfoDto, 0, len(sessions))
	for i := range sessions {
		sess := &sessions[i]
		if !currentUser.IsAdmin() && sess.UserID != currentUser.ID {
			continue
		}
		u := userCache[sess.UserID]
		if u == nil {
			if loaded, loadErr := h.deps.UserService.GetByID(c.Request().Context(), sess.UserID); loadErr == nil {
				u = loaded
				userCache[sess.UserID] = loaded
			}
		}
		out = append(out, mapSessionToDto(sess, u, serverID))
	}
	return c.JSON(http.StatusOK, out)
}
