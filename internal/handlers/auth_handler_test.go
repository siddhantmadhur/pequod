package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/handlers"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/services"
)

func TestHandleError(t *testing.T) {
	e := echo.New()
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"ErrInvalidCredentials", domain.ErrInvalidCredentials, http.StatusBadRequest},
		{"ErrPasswordTooShort", domain.ErrPasswordTooShort, http.StatusBadRequest},
		{"ErrPasswordTooLong", domain.ErrPasswordTooLong, http.StatusBadRequest},
		{"ErrInvalidUsername", domain.ErrInvalidUsername, http.StatusBadRequest},
		{"ErrInvalidInput", domain.ErrInvalidInput, http.StatusBadRequest},
		{"ErrInvalidInvite", domain.ErrInvalidInvite, http.StatusBadRequest},
		{"ErrOAuthProviderDisabled", domain.ErrOAuthProviderDisabled, http.StatusBadRequest},
		{"ErrUnauthorized", domain.ErrUnauthorized, http.StatusUnauthorized},
		{"ErrAppPasswordRevoked", domain.ErrAppPasswordRevoked, http.StatusUnauthorized},
		{"ErrWizardAlreadyDone", domain.ErrWizardAlreadyDone, http.StatusUnauthorized},
		{"ErrForbidden", domain.ErrForbidden, http.StatusForbidden},
		{"ErrAccountDisabled", domain.ErrAccountDisabled, http.StatusForbidden},
		{"ErrAccountPendingApproval", domain.ErrAccountPendingApproval, http.StatusForbidden},
		{"ErrTranscodingForbidden", domain.ErrTranscodingForbidden, http.StatusForbidden},
		{"ErrNotFound", domain.ErrNotFound, http.StatusNotFound},
		{"ErrSessionNotFound", domain.ErrSessionNotFound, http.StatusNotFound},
		{"ErrUserAlreadyExists", domain.ErrUserAlreadyExists, http.StatusConflict},
		{"ErrInviteExpired", domain.ErrInviteExpired, http.StatusGone},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)
			_ = handlers.HandleError(c, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("%s: expected %d, got %d (%s)", tc.name, tc.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAuthHandler_LoginAndRefresh(t *testing.T) {
	e := echo.New()
	mockAuth := &mockAuthService{}
	mockOAuth := &mockOAuthService{}
	mockServer := &mockServerService{FinishedWizard: true}
	handler := handlers.NewAuthHandler(mockAuth, mockOAuth, mockServer)

	t.Run("successful login returns 200 and token pair", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"username": "admin",
			"password": "password123",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		if err := handler.Login(e.NewContext(req, rec)); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var res map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		data := res["data"].(map[string]interface{})
		if data["access_token"] != "mock-access-token" {
			t.Fatalf("unexpected response: %v", res)
		}
	})

	t.Run("disabled account returns 403", func(t *testing.T) {
		mockAuth.loginFunc = func(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
			return nil, domain.ErrAccountDisabled
		}
		defer func() { mockAuth.loginFunc = nil }()

		body, _ := json.Marshal(map[string]string{"username": "u", "password": "p"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		_ = handler.Login(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("pending approval returns 403", func(t *testing.T) {
		mockAuth.loginFunc = func(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
			return nil, domain.ErrAccountPendingApproval
		}
		defer func() { mockAuth.loginFunc = nil }()

		body, _ := json.Marshal(map[string]string{"username": "u", "password": "p"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		_ = handler.Login(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("refresh with Bearer header returns 200", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer valid-refresh")
		rec := httptest.NewRecorder()

		_ = handler.RefreshToken(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("refresh with JSON body returns 200", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"refresh_token": "valid-refresh-body"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		_ = handler.RefreshToken(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("refresh missing token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		rec := httptest.NewRecorder()

		_ = handler.RefreshToken(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	})
}

func TestAuthHandler_RegisterAndLogout(t *testing.T) {
	e := echo.New()
	loggedOutSession := ""
	mockAuth := &mockAuthService{
		logoutFunc: func(ctx context.Context, sessionID string) error {
			loggedOutSession = sessionID
			return nil
		},
	}
	handler := handlers.NewAuthHandler(mockAuth, &mockOAuthService{}, &mockServerService{FinishedWizard: true})

	t.Run("register with invite returns 201 with user and tokens", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"token":        "inv-123",
			"username":     "alice",
			"password":     "password123",
			"display_name": "Alice",
			"email":        "alice@example.com",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		_ = handler.Register(e.NewContext(req, rec))
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
		}
		var res map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		if res["user"] == nil || res["tokens"] == nil {
			t.Fatalf("expected user and tokens in register response, got %v", res)
		}
	})

	t.Run("expired invite returns 410 Gone", func(t *testing.T) {
		mockAuth.registerFunc = func(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error) {
			return nil, nil, domain.ErrInviteExpired
		}
		defer func() { mockAuth.registerFunc = nil }()

		body, _ := json.Marshal(map[string]string{"token": "old", "username": "bob", "password": "password123"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()

		_ = handler.Register(e.NewContext(req, rec))
		if rec.Code != http.StatusGone {
			t.Fatalf("expected 410, got %d", rec.Code)
		}
	})

	t.Run("logout revokes session", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.Set(middleware.UserContextKey, &domain.User{ID: 1, Username: "admin", SessionID: "sess-xyz"})

		_ = handler.Logout(c)
		if rec.Code != http.StatusOK || loggedOutSession != "sess-xyz" {
			t.Fatalf("expected 200 and sess-xyz revoked, got %d %q", rec.Code, loggedOutSession)
		}
	})
}

func TestAuthHandler_OAuth(t *testing.T) {
	e := echo.New()
	mockOAuth := &mockOAuthService{
		providers: []domain.OAuthProviderInfo{
			{Name: "google", DisplayName: "Google"},
		},
		authURL: "https://accounts.google.com/o/oauth2/v2/auth?state=abc",
	}
	handler := handlers.NewAuthHandler(&mockAuthService{}, mockOAuth, &mockServerService{FinishedWizard: true})

	t.Run("list providers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/providers", nil)
		rec := httptest.NewRecorder()
		_ = handler.ListOAuthProviders(e.NewContext(req, rec))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "google") {
			t.Fatalf("expected 200 with google provider, got %d %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("oauth start mode=json returns 200 url", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/start?mode=json&invite_token=inv1", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("provider")
		c.SetParamValues("google")

		_ = handler.OAuthStart(c)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var res map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		if res["url"] == "" {
			t.Fatalf("expected url in response, got %v", res)
		}
	})

	t.Run("oauth start default redirects 302", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/start", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("provider")
		c.SetParamValues("google")

		_ = handler.OAuthStart(c)
		if rec.Code != http.StatusFound {
			t.Fatalf("expected 302, got %d", rec.Code)
		}
	})

	t.Run("oauth callback redirects with tokens", func(t *testing.T) {
		mockOAuth.callbackFunc = func(ctx context.Context, provider, code, state string) (*services.OAuthCallbackResult, error) {
			return &services.OAuthCallbackResult{
				User:   &domain.User{ID: 1, Username: "alice"},
				Tokens: &domain.TokenPair{AccessToken: "at1", RefreshToken: "rt1"},
			}, nil
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/callback?code=c&state=s", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("provider")
		c.SetParamValues("google")

		_ = handler.OAuthCallback(c)
		if rec.Code != http.StatusFound {
			t.Fatalf("expected 302, got %d", rec.Code)
		}
		loc := rec.Header().Get("Location")
		if !strings.Contains(loc, "/#/oauth-callback?access_token=at1&refresh_token=rt1") {
			t.Fatalf("unexpected redirect location: %s", loc)
		}
	})

	t.Run("oauth callback redirects to pending-approval", func(t *testing.T) {
		mockOAuth.callbackFunc = func(ctx context.Context, provider, code, state string) (*services.OAuthCallbackResult, error) {
			return &services.OAuthCallbackResult{
				User:            &domain.User{ID: 2, Username: "bob", IsApproved: false},
				PendingApproval: true,
			}, nil
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/callback?code=c&state=s", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("provider")
		c.SetParamValues("google")

		_ = handler.OAuthCallback(c)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/#/pending-approval" {
			t.Fatalf("expected redirect to /#/pending-approval, got %d %s", rec.Code, rec.Header().Get("Location"))
		}
	})

	t.Run("oauth callback returns JSON when Accept application/json", func(t *testing.T) {
		mockOAuth.callbackFunc = func(ctx context.Context, provider, code, state string) (*services.OAuthCallbackResult, error) {
			return &services.OAuthCallbackResult{
				User:   &domain.User{ID: 1, Username: "alice", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()},
				Tokens: &domain.TokenPair{AccessToken: "at2", RefreshToken: "rt2"},
			}, nil
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/google/callback?code=c&state=s", nil)
		req.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("provider")
		c.SetParamValues("google")

		_ = handler.OAuthCallback(c)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var res services.OAuthCallbackResult
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("failed to decode JSON: %v", err)
		}
		if res.Tokens == nil || res.Tokens.AccessToken != "at2" {
			t.Fatalf("unexpected callback JSON: %+v", res)
		}
	})
}
