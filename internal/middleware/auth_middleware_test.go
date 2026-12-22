package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

type mockAuthService struct {
	validateFunc func(ctx context.Context, tokenString string) (*domain.User, error)
}

func (m *mockAuthService) Login(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	return nil, nil
}

func (m *mockAuthService) RefreshToken(ctx context.Context, refreshTokenString string) (*domain.TokenPair, error) {
	return nil, nil
}

func (m *mockAuthService) CreateUser(ctx context.Context, currentUser *domain.User, username, password string, permLevel int64, isWizardMode bool) (*domain.User, error) {
	return nil, nil
}

func (m *mockAuthService) RegisterWithInvite(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error) {
	return nil, nil, nil
}

func (m *mockAuthService) ValidateToken(ctx context.Context, tokenString string) (*domain.User, error) {
	if m.validateFunc != nil {
		return m.validateFunc(ctx, tokenString)
	}
	return nil, domain.ErrUnauthorized
}

func (m *mockAuthService) Logout(ctx context.Context, sessionID string) error {
	return nil
}

func (m *mockAuthService) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	return nil
}

func (m *mockAuthService) IssueTokensForUser(ctx context.Context, user *domain.User, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	return nil, nil
}

func (m *mockAuthService) CreateAppPassword(ctx context.Context, userID int64, name, customPassword string) (*domain.JellyfinAppPasswordCreated, error) {
	return nil, nil
}

func (m *mockAuthService) ListAppPasswords(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	return nil, nil
}

func (m *mockAuthService) RevokeAppPassword(ctx context.Context, userID int64, appPasswordID int64) error {
	return nil
}

func (m *mockAuthService) AuthenticateJellyfin(ctx context.Context, usernameOrEmail, password, deviceID, deviceName, clientName, clientVersion, remoteAddr string) (*domain.User, *domain.Session, string, error) {
	return nil, nil, "", nil
}

func (m *mockAuthService) ValidateJellyfinToken(ctx context.Context, token string) (*domain.User, *domain.Session, error) {
	return nil, nil, nil
}

type mockServerService struct {
	wizardCompleted bool
}

func (m *mockServerService) GetServerInfo() (*domain.ServerInformation, error) {
	return nil, nil
}

func (m *mockServerService) FinishWizard() error {
	m.wizardCompleted = true
	return nil
}

func (m *mockServerService) IsWizardCompleted() bool {
	return m.wizardCompleted
}

func TestAuthMiddleware(t *testing.T) {
	t.Run("RequireAuth", func(t *testing.T) {
		e := echo.New()
		activeUser := &domain.User{
			ID:         1,
			UUID:       domain.NewUUID(),
			Username:   "testuser",
			Role:       domain.RoleUser,
			IsApproved: true,
		}
		unapprovedUser := &domain.User{
			ID:         2,
			UUID:       domain.NewUUID(),
			Username:   "pendinguser",
			Role:       domain.RoleUser,
			IsApproved: false,
		}
		disabledUser := &domain.User{
			ID:         3,
			UUID:       domain.NewUUID(),
			Username:   "disableduser",
			Role:       domain.RoleUser,
			IsApproved: true,
			IsDisabled: true,
		}

		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				switch tokenString {
				case "valid-jwt-token":
					return activeUser, nil
				case "pending-jwt-token":
					return unapprovedUser, nil
				case "disabled-jwt-token":
					return nil, domain.ErrAccountDisabled
				case "disabled-user-struct-token":
					return disabledUser, nil
				default:
					return nil, domain.ErrUnauthorized
				}
			},
		}
		mw := middleware.NewAuthMiddleware(authSvc, &mockServerService{})
		handler := mw.RequireAuth(func(c echo.Context) error {
			user := middleware.CurrentUser(c)
			if user == nil {
				return c.String(http.StatusInternalServerError, "user missing in context")
			}
			return c.String(http.StatusOK, user.Username)
		})

		// Missing Authorization header
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for missing header, got %d", rec.Code)
		}

		// Invalid token in header
		req = httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer invalid-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for invalid token, got %d", rec.Code)
		}

		// Reject query param tokens
		req = httptest.NewRequest(http.MethodGet, "/test?token=valid-jwt-token", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for query param token in RequireAuth, got %d", rec.Code)
		}

		// Valid active user
		req = httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer valid-jwt-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK || rec.Body.String() != "testuser" {
			t.Errorf("expected 200 testuser, got %d %q", rec.Code, rec.Body.String())
		}

		// Non-disabled unapproved user allowed in RequireAuth
		req = httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer pending-jwt-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK || rec.Body.String() != "pendinguser" {
			t.Errorf("expected 200 pendinguser for unapproved user in RequireAuth, got %d %q", rec.Code, rec.Body.String())
		}

		// Disabled user (error from ValidateToken) -> 403 Forbidden
		req = httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer disabled-jwt-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for disabled user error, got %d", rec.Code)
		}

		// Disabled user (struct flag) -> 403 Forbidden
		req = httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set("Authorization", "Bearer disabled-user-struct-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for disabled user struct, got %d", rec.Code)
		}
	})

	t.Run("RequireApprovedAuth", func(t *testing.T) {
		e := echo.New()
		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				switch tokenString {
				case "approved":
					return &domain.User{ID: 1, Username: "approved", Role: domain.RoleUser, IsApproved: true}, nil
				case "pending":
					return &domain.User{ID: 2, Username: "pending", Role: domain.RoleUser, IsApproved: false}, nil
				case "disabled":
					return nil, domain.ErrAccountDisabled
				default:
					return nil, domain.ErrUnauthorized
				}
			},
		}
		mw := middleware.NewAuthMiddleware(authSvc, &mockServerService{})
		handler := mw.RequireApprovedAuth(func(c echo.Context) error {
			return c.String(http.StatusOK, middleware.CurrentUser(c).Username)
		})

		// Approved -> 200
		req := httptest.NewRequest(http.MethodGet, "/items", nil)
		req.Header.Set("Authorization", "Bearer approved")
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 for approved user, got %d", rec.Code)
		}

		// Pending -> 403
		req = httptest.NewRequest(http.MethodGet, "/items", nil)
		req.Header.Set("Authorization", "Bearer pending")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for pending user, got %d", rec.Code)
		}

		// Disabled -> 403
		req = httptest.NewRequest(http.MethodGet, "/items", nil)
		req.Header.Set("Authorization", "Bearer disabled")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for disabled user, got %d", rec.Code)
		}
	})

	t.Run("RequireStreamAuth", func(t *testing.T) {
		e := echo.New()
		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				switch tokenString {
				case "valid-jwt-token":
					return &domain.User{ID: 1, Username: "testuser", Role: domain.RoleUser, IsApproved: true}, nil
				case "pending-token":
					return &domain.User{ID: 2, Username: "pending", Role: domain.RoleUser, IsApproved: false}, nil
				case "disabled-token":
					return nil, domain.ErrAccountDisabled
				default:
					return nil, domain.ErrUnauthorized
				}
			},
		}
		mw := middleware.NewAuthMiddleware(authSvc, &mockServerService{})
		handler := mw.RequireStreamAuth(func(c echo.Context) error {
			user := middleware.CurrentUser(c)
			if user == nil {
				return c.String(http.StatusInternalServerError, "user missing")
			}
			return c.String(http.StatusOK, user.Username)
		})

		// Missing token -> 401
		req := httptest.NewRequest(http.MethodGet, "/stream/master.m3u8", nil)
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for missing token, got %d", rec.Code)
		}

		// Valid Bearer header -> 200
		req = httptest.NewRequest(http.MethodGet, "/stream/master.m3u8", nil)
		req.Header.Set("Authorization", "Bearer valid-jwt-token")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 for header token, got %d", rec.Code)
		}

		// Valid ?token= query param -> 200
		req = httptest.NewRequest(http.MethodGet, "/stream/master.m3u8?token=valid-jwt-token", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK || rec.Body.String() != "testuser" {
			t.Errorf("expected 200 testuser for query token, got %d %q", rec.Code, rec.Body.String())
		}

		// Unapproved user via ?token= -> 403
		req = httptest.NewRequest(http.MethodGet, "/stream/master.m3u8?token=pending-token", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for pending user in RequireStreamAuth, got %d", rec.Code)
		}

		// Disabled user via ?token= -> 403
		req = httptest.NewRequest(http.MethodGet, "/stream/master.m3u8?token=disabled-token", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for disabled user in RequireStreamAuth, got %d", rec.Code)
		}
	})

	t.Run("RequireAdmin", func(t *testing.T) {
		e := echo.New()
		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				switch tokenString {
				case "admin":
					return &domain.User{ID: 1, Username: "admin", Role: domain.RoleAdmin, IsApproved: true}, nil
				case "unapproved-admin":
					return &domain.User{ID: 2, Username: "admin2", Role: domain.RoleAdmin, IsApproved: false}, nil
				case "regular":
					return &domain.User{ID: 3, Username: "regular", Role: domain.RoleUser, IsApproved: true}, nil
				default:
					return nil, domain.ErrUnauthorized
				}
			},
		}
		mw := middleware.NewAuthMiddleware(authSvc, &mockServerService{})
		handler := mw.RequireAdmin(func(c echo.Context) error {
			return c.String(http.StatusOK, "admin-ok")
		})

		// Approved admin -> 200
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Header.Set("Authorization", "Bearer admin")
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 for approved admin, got %d", rec.Code)
		}

		// Unapproved admin -> 403
		req = httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Header.Set("Authorization", "Bearer unapproved-admin")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for unapproved admin, got %d", rec.Code)
		}

		// Regular user -> 403
		req = httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.Header.Set("Authorization", "Bearer regular")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for regular user, got %d", rec.Code)
		}
	})

	t.Run("RequireWizardActive", func(t *testing.T) {
		e := echo.New()
		serverSvc := &mockServerService{wizardCompleted: false}
		mw := middleware.NewAuthMiddleware(&mockAuthService{}, serverSvc)
		handler := mw.RequireWizardActive(func(c echo.Context) error {
			return c.String(http.StatusOK, "wizard-ok")
		})

		req := httptest.NewRequest(http.MethodPost, "/wizard/setup", nil)
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 when wizard active, got %d", rec.Code)
		}

		serverSvc.wizardCompleted = true
		req = httptest.NewRequest(http.MethodPost, "/wizard/setup", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 when wizard completed, got %d", rec.Code)
		}
	})

	t.Run("RequireAdminOrWizard", func(t *testing.T) {
		e := echo.New()
		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				if tokenString == "admin" {
					return &domain.User{ID: 1, Username: "admin", Role: domain.RoleAdmin, IsApproved: true}, nil
				}
				if tokenString == "regular" {
					return &domain.User{ID: 2, Username: "regular", Role: domain.RoleUser, IsApproved: true}, nil
				}
				return nil, domain.ErrUnauthorized
			},
		}
		serverSvc := &mockServerService{wizardCompleted: false}
		mw := middleware.NewAuthMiddleware(authSvc, serverSvc)
		handler := mw.RequireAdminOrWizard(func(c echo.Context) error {
			return c.String(http.StatusOK, "ok")
		})

		// Wizard active -> unauthenticated allowed
		req := httptest.NewRequest(http.MethodGet, "/setup", nil)
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 during wizard mode, got %d", rec.Code)
		}

		serverSvc.wizardCompleted = true
		// Wizard done + admin -> 200
		req = httptest.NewRequest(http.MethodGet, "/setup", nil)
		req.Header.Set("Authorization", "Bearer admin")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 for admin after wizard, got %d", rec.Code)
		}

		// Wizard done + regular -> 403
		req = httptest.NewRequest(http.MethodGet, "/setup", nil)
		req.Header.Set("Authorization", "Bearer regular")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for regular user after wizard, got %d", rec.Code)
		}

		// Wizard done + unauthenticated -> 401
		req = httptest.NewRequest(http.MethodGet, "/setup", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for unauthenticated after wizard, got %d", rec.Code)
		}
	})

	t.Run("RequireAuthOrWizard", func(t *testing.T) {
		e := echo.New()
		authSvc := &mockAuthService{
			validateFunc: func(ctx context.Context, tokenString string) (*domain.User, error) {
				if tokenString == "approved" {
					return &domain.User{ID: 1, Username: "approved", Role: domain.RoleUser, IsApproved: true}, nil
				}
				if tokenString == "pending" {
					return &domain.User{ID: 2, Username: "pending", Role: domain.RoleUser, IsApproved: false}, nil
				}
				return nil, domain.ErrUnauthorized
			},
		}
		serverSvc := &mockServerService{wizardCompleted: false}
		mw := middleware.NewAuthMiddleware(authSvc, serverSvc)
		handler := mw.RequireAuthOrWizard(func(c echo.Context) error {
			return c.String(http.StatusOK, "ok")
		})

		// Wizard active -> unauthenticated allowed
		req := httptest.NewRequest(http.MethodGet, "/libraries", nil)
		rec := httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 when wizard active, got %d", rec.Code)
		}

		serverSvc.wizardCompleted = true
		// Wizard done + approved -> 200
		req = httptest.NewRequest(http.MethodGet, "/libraries", nil)
		req.Header.Set("Authorization", "Bearer approved")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 for approved user after wizard, got %d", rec.Code)
		}

		// Wizard done + pending -> 403 (enforces approved when wizard finished)
		req = httptest.NewRequest(http.MethodGet, "/libraries", nil)
		req.Header.Set("Authorization", "Bearer pending")
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403 for unapproved user after wizard, got %d", rec.Code)
		}

		// Wizard done + unauthenticated -> 401
		req = httptest.NewRequest(http.MethodGet, "/libraries", nil)
		rec = httptest.NewRecorder()
		_ = handler(e.NewContext(req, rec))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for unauthenticated after wizard, got %d", rec.Code)
		}
	})
}
