package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type AuthHandler struct {
	authService   services.AuthService
	oauthService  services.OAuthService
	serverService services.ServerService
}

func NewAuthHandler(authService services.AuthService, oauthService services.OAuthService, serverService services.ServerService) *AuthHandler {
	return &AuthHandler{
		authService:   authService,
		oauthService:  oauthService,
		serverService: serverService,
	}
}

type LoginRequest struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	Device        string `json:"device"`
	DeviceName    string `json:"device_name"`
	ClientName    string `json:"client_name"`
	ClientVersion string `json:"client_version"`
}

func (h *AuthHandler) Login(c echo.Context) error {
	var req LoginRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	tokens, err := h.authService.Login(c.Request().Context(), req.Username, req.Password, req.Device, req.DeviceName, req.ClientName, req.ClientVersion)
	if err != nil {
		return HandleError(c, err)
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"message": "Login successful",
		"data": map[string]string{
			"access_token":  tokens.AccessToken,
			"refresh_token": tokens.RefreshToken,
		},
	})
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *AuthHandler) RefreshToken(c echo.Context) error {
	var rawRefreshToken string
	authHeader := c.Request().Header.Get("Authorization")
	if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
		rawRefreshToken = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	} else {
		var req RefreshRequest
		if c.Request().Body != nil && c.Request().ContentLength != 0 {
			if err := c.Bind(&req); err != nil {
				return HandleError(c, domain.ErrInvalidInput)
			}
			rawRefreshToken = strings.TrimSpace(req.RefreshToken)
		}
	}

	if rawRefreshToken == "" {
		return HandleError(c, domain.ErrUnauthorized)
	}

	tokens, err := h.authService.RefreshToken(c.Request().Context(), rawRefreshToken)
	if err != nil {
		return HandleError(c, err)
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"message": "Refresh successful",
		"data": map[string]string{
			"access_token":  tokens.AccessToken,
			"refresh_token": tokens.RefreshToken,
		},
	})
}

func (h *AuthHandler) Logout(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser != nil && currentUser.SessionID != "" {
		_ = h.authService.Logout(c.Request().Context(), currentUser.SessionID)
	}

	return c.JSON(http.StatusOK, map[string]string{
		"message": "Successfully logged out",
	})
}

type RegisterRequest struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

func (h *AuthHandler) Register(c echo.Context) error {
	var req RegisterRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	user, tokens, err := h.authService.RegisterWithInvite(c.Request().Context(), req.Token, req.Username, req.Password, req.DisplayName, req.Email)
	if err != nil {
		return HandleError(c, err)
	}

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"user":   user,
		"tokens": tokens,
	})
}

func (h *AuthHandler) ListOAuthProviders(c echo.Context) error {
	if h.oauthService == nil {
		return c.JSON(http.StatusOK, []domain.OAuthProviderInfo{})
	}
	providers := h.oauthService.ListEnabledProviders()
	if providers == nil {
		providers = []domain.OAuthProviderInfo{}
	}
	return c.JSON(http.StatusOK, providers)
}

func (h *AuthHandler) OAuthStart(c echo.Context) error {
	if h.oauthService == nil {
		return HandleError(c, domain.ErrOAuthProviderDisabled)
	}

	provider := c.Param("provider")
	inviteToken := c.QueryParam("invite_token")
	mode := c.QueryParam("mode")

	authURL, err := h.oauthService.GetAuthURL(c.Request().Context(), provider, inviteToken, nil)
	if err != nil {
		return HandleError(c, err)
	}

	if strings.EqualFold(mode, "json") {
		return c.JSON(http.StatusOK, map[string]string{
			"url": authURL,
		})
	}
	return c.Redirect(http.StatusFound, authURL)
}

func (h *AuthHandler) OAuthCallback(c echo.Context) error {
	wantsJSON := strings.Contains(strings.ToLower(c.Request().Header.Get("Accept")), "application/json") ||
		strings.EqualFold(c.QueryParam("format"), "json")

	if h.oauthService == nil {
		if wantsJSON {
			return HandleError(c, domain.ErrOAuthProviderDisabled)
		}
		return c.Redirect(http.StatusFound, "/#/login?error="+url.QueryEscape(domain.ErrOAuthProviderDisabled.Error()))
	}

	provider := c.Param("provider")
	if errParam := strings.TrimSpace(c.QueryParam("error")); errParam != "" {
		if wantsJSON {
			return HandleError(c, domain.ErrUnauthorized)
		}
		return c.Redirect(http.StatusFound, "/#/login?error="+url.QueryEscape(errParam))
	}

	code := c.QueryParam("code")
	state := c.QueryParam("state")
	res, err := h.oauthService.HandleCallback(c.Request().Context(), provider, code, state)
	if err != nil {
		if wantsJSON {
			return HandleError(c, err)
		}
		return c.Redirect(http.StatusFound, "/#/login?error="+url.QueryEscape(err.Error()))
	}

	if wantsJSON {
		return c.JSON(http.StatusOK, res)
	}

	if res.Linked {
		return c.Redirect(http.StatusFound, "/#/account?oauth_linked="+url.QueryEscape(provider))
	}
	if res.PendingApproval {
		return c.Redirect(http.StatusFound, "/#/pending-approval")
	}
	if res.Tokens != nil {
		target := "/#/oauth-callback?access_token=" + url.QueryEscape(res.Tokens.AccessToken) +
			"&refresh_token=" + url.QueryEscape(res.Tokens.RefreshToken)
		return c.Redirect(http.StatusFound, target)
	}
	return c.Redirect(http.StatusFound, "/#/login")
}
