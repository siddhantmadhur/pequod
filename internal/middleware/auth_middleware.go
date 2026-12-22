package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/services"
)

const UserContextKey = "authenticated_user"

type AuthMiddleware struct {
	authService   services.AuthService
	serverService services.ServerService
}

func NewAuthMiddleware(authService services.AuthService, serverService services.ServerService) *AuthMiddleware {
	return &AuthMiddleware{
		authService:   authService,
		serverService: serverService,
	}
}

// CurrentUser extracts the authenticated user from the echo context.
func CurrentUser(c echo.Context) *domain.User {
	u, ok := c.Get(UserContextKey).(*domain.User)
	if !ok {
		return nil
	}
	return u
}

// RequireAuth ensures that the incoming request contains a valid Bearer JWT header.
// Tokens in URL query parameters are rejected here to prevent credential leakage in proxy and server logs.
// Non-disabled unapproved users are allowed through so they can inspect their own profile (/api/v1/users/me).
func (m *AuthMiddleware) RequireAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		authHeader := c.Request().Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Authorization token not provided in request header",
			})
		}

		tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		if tokenStr == "" {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Authorization token not provided in request header",
			})
		}

		user, err := m.authService.ValidateToken(c.Request().Context(), tokenStr)
		if err != nil {
			if errors.Is(err, domain.ErrAccountDisabled) {
				return c.JSON(http.StatusForbidden, map[string]string{
					"message": domain.ErrAccountDisabled.Error(),
					"error":   err.Error(),
				})
			}
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Token not valid or session revoked",
				"error":   err.Error(),
			})
		}
		if user == nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Token not valid or session revoked",
			})
		}
		if user.IsDisabled {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": domain.ErrAccountDisabled.Error(),
				"error":   domain.ErrAccountDisabled.Error(),
			})
		}

		c.Set(UserContextKey, user)
		return next(c)
	}
}

// RequireApprovedAuth wraps RequireAuth and additionally rejects unapproved users with 403 Forbidden.
func (m *AuthMiddleware) RequireApprovedAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return m.RequireAuth(func(c echo.Context) error {
		user := CurrentUser(c)
		if user == nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Authorization required",
			})
		}
		if user.IsDisabled {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": domain.ErrAccountDisabled.Error(),
				"error":   domain.ErrAccountDisabled.Error(),
			})
		}
		if !user.IsApproved {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": domain.ErrAccountPendingApproval.Error(),
				"error":   domain.ErrAccountPendingApproval.Error(),
			})
		}
		return next(c)
	})
}

// RequireStreamAuth provides authentication specifically for media playback (HLS master playlist, segments, direct play, subtitles).
// It accepts Bearer headers and falls back to ?token= query parameter for external players (MPV, VLC, <video> elements).
// Disabled and unapproved users are rejected with 403 Forbidden.
func (m *AuthMiddleware) RequireStreamAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		var tokenStr string
		authHeader := c.Request().Header.Get("Authorization")
		if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		} else if qToken := strings.TrimSpace(c.QueryParam("token")); qToken != "" {
			tokenStr = qToken
		}

		if tokenStr == "" {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Streaming authorization token not provided",
			})
		}

		user, err := m.authService.ValidateToken(c.Request().Context(), tokenStr)
		if err != nil {
			if errors.Is(err, domain.ErrAccountDisabled) {
				return c.JSON(http.StatusForbidden, map[string]string{
					"message": domain.ErrAccountDisabled.Error(),
					"error":   err.Error(),
				})
			}
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Streaming token not valid or session revoked",
				"error":   err.Error(),
			})
		}
		if user == nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Streaming token not valid or session revoked",
			})
		}
		if user.IsDisabled {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": domain.ErrAccountDisabled.Error(),
				"error":   domain.ErrAccountDisabled.Error(),
			})
		}
		if !user.IsApproved {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": domain.ErrAccountPendingApproval.Error(),
				"error":   domain.ErrAccountPendingApproval.Error(),
			})
		}

		c.Set(UserContextKey, user)
		return next(c)
	}
}

// RequireAdmin wraps RequireApprovedAuth and ensures the user has administrator privileges (RoleAdmin == 0).
func (m *AuthMiddleware) RequireAdmin(next echo.HandlerFunc) echo.HandlerFunc {
	return m.RequireApprovedAuth(func(c echo.Context) error {
		user := CurrentUser(c)
		if user == nil || user.Role != domain.RoleAdmin {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": "Administrator privileges required",
				"error":   domain.ErrForbidden.Error(),
			})
		}
		return next(c)
	})
}

// RequireAdminOrWizard allows unauthenticated access if the setup wizard is active, or requires admin otherwise.
func (m *AuthMiddleware) RequireAdminOrWizard(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if !m.serverService.IsWizardCompleted() {
			return next(c)
		}
		return m.RequireAdmin(next)(c)
	}
}

// RequireAuthOrWizard allows unauthenticated access if setup wizard is active, or requires approved authentication otherwise.
func (m *AuthMiddleware) RequireAuthOrWizard(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if !m.serverService.IsWizardCompleted() {
			return next(c)
		}
		return m.RequireApprovedAuth(next)(c)
	}
}

// RequireWizardActive blocks access once the initial wizard has finished.
func (m *AuthMiddleware) RequireWizardActive(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if m.serverService.IsWizardCompleted() {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": domain.ErrWizardAlreadyDone.Error(),
				"msg":     "Server is already setup and you no longer have access to this feature",
			})
		}
		return next(c)
	}
}
