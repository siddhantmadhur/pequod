package services_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/services"
	"golang.org/x/crypto/bcrypt"
)

type mockDOAuthRepo struct {
	mu     sync.Mutex
	nextID int64
	items  []*domain.OAuthIdentity
}

func newMockDOAuthRepo() *mockDOAuthRepo {
	return &mockDOAuthRepo{nextID: 1}
}

func (m *mockDOAuthRepo) Create(ctx context.Context, identity *domain.OAuthIdentity) (*domain.OAuthIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.items {
		if existing.Provider == identity.Provider && existing.ProviderUserID == identity.ProviderUserID {
			return nil, domain.ErrUserAlreadyExists
		}
		if existing.UserID == identity.UserID && existing.Provider == identity.Provider {
			return nil, domain.ErrUserAlreadyExists
		}
	}
	cp := *identity
	cp.ID = m.nextID
	m.nextID++
	m.items = append(m.items, &cp)
	out := cp
	return &out, nil
}

func (m *mockDOAuthRepo) GetByProviderUser(ctx context.Context, provider, providerUserID string) (*domain.OAuthIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ident := range m.items {
		if ident.Provider == provider && ident.ProviderUserID == providerUserID {
			cp := *ident
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDOAuthRepo) GetByUserID(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]domain.OAuthIdentity, 0)
	for _, ident := range m.items {
		if ident.UserID == userID {
			res = append(res, *ident)
		}
	}
	return res, nil
}

func (m *mockDOAuthRepo) DeleteByUserAndProvider(ctx context.Context, userID int64, provider string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, ident := range m.items {
		if ident.UserID == userID && ident.Provider == provider {
			m.items = append(m.items[:i], m.items[i+1:]...)
			return nil
		}
	}
	return nil
}

func TestServerService(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		ServerID:         "abc123def456",
		ServerName:       "Test Pequod",
		JellyfinBasePath: "/jf",
		RegistrationMode: domain.RegistrationModeApprovalRequired,
		PersistentDir:    dir,
		Mutex:            &sync.Mutex{},
		OAuth: config.OAuthConfig{
			Google: config.OAuthProviderConfig{Enabled: true, ClientID: "g-id"},
			OIDC:   config.OIDCProviderConfig{Enabled: true, DisplayName: "Authentik", IssuerURL: "https://idp.example.com", ClientID: "o-id"},
		},
	}

	svc := services.NewServerService(cfg)

	t.Setenv("PEQUOD_VERSION", "")
	info, err := svc.GetServerInfo()
	if err != nil {
		t.Fatalf("GetServerInfo failed: %v", err)
	}
	if info.ServerVersion != "0.2.0" {
		t.Fatalf("expected default version 0.2.0, got %q", info.ServerVersion)
	}
	if info.ServerID != "abc123def456" || info.ServerName != "Test Pequod" || info.JellyfinBasePath != "/jf" || info.RegistrationMode != domain.RegistrationModeApprovalRequired {
		t.Fatalf("unexpected server info: %+v", info)
	}
	if len(info.OAuthProviders) != 2 || info.OAuthProviders[0].Name != "google" || info.OAuthProviders[1].DisplayName != "Authentik" {
		t.Fatalf("unexpected OAuthProviders: %+v", info.OAuthProviders)
	}

	t.Setenv("PEQUOD_VERSION", "0.9.1")
	info2, err := svc.GetServerInfo()
	if err != nil || info2.ServerVersion != "0.9.1" {
		t.Fatalf("expected PEQUOD_VERSION 0.9.1, got %q err=%v", info2.ServerVersion, err)
	}

	if svc.IsWizardCompleted() {
		t.Fatal("expected wizard initially incomplete")
	}
	if err := svc.FinishWizard(); err != nil {
		t.Fatalf("FinishWizard failed: %v", err)
	}
	if !svc.IsWizardCompleted() {
		t.Fatal("expected wizard completed after FinishWizard")
	}
}

func TestActivityService(t *testing.T) {
	repo := newMockDActivityRepo()
	svc := services.NewActivityService(repo)
	ctx := context.Background()

	uid := int64(7)
	itemID := int64(42)
	svc.Log(ctx, &uid, "media.scan", &itemID, "Scanned movie", "", "{}")

	logs, total, err := svc.ListLogs(ctx, 0, 10)
	if err != nil || total != 1 || len(logs) != 1 {
		t.Fatalf("expected 1 log, got total=%d len=%d err=%v", total, len(logs), err)
	}
	if logs[0].Severity != "info" {
		t.Fatalf("expected default severity info, got %s", logs[0].Severity)
	}

	histID, err := svc.StartPlayback(ctx, uid, itemID, "Pequod Web", "Chrome", "DirectPlay")
	if err != nil || histID == 0 {
		t.Fatalf("StartPlayback failed: id=%d err=%v", histID, err)
	}
	if err := svc.StopPlayback(ctx, histID, 120); err != nil {
		t.Fatalf("StopPlayback failed: %v", err)
	}

	hist, hTotal, err := svc.GetUserHistory(ctx, uid, 0, 10)
	if err != nil || hTotal != 1 || len(hist) != 1 || hist[0].DurationSeconds != 120 {
		t.Fatalf("unexpected history: %+v total=%d err=%v", hist, hTotal, err)
	}

	stats, err := svc.GetStats(ctx, 7)
	if err != nil || stats.TotalPlays != 1 || stats.TotalWatchSeconds != 120 || stats.ActiveUsers != 1 {
		t.Fatalf("unexpected stats: %+v err=%v", stats, err)
	}
}

func TestUserService(t *testing.T) {
	ctx := context.Background()
	userRepo := newMockDUserRepo()
	inviteRepo := newMockDInviteRepo()
	sessionRepo := newMockDSessionRepo()
	activitySvc := services.NewActivityService(newMockDActivityRepo())
	svc := services.NewUserService(userRepo, inviteRepo, sessionRepo, activitySvc)

	u, err := svc.CreateUser(ctx, services.CreateUserParams{
		Username:    "bob_user",
		Password:    "secret1234",
		Email:       "bob@example.com",
		DisplayName: "Bob",
		Role:        domain.RoleUser,
		LibraryIDs:  []int64{1, 2},
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Seed active sessions for Bob (both Pequod and Jellyfin)
	_ = sessionRepo.Create(ctx, &domain.Session{
		ID:               "sess-pequod",
		UserID:           u.ID,
		SessionType:      domain.SessionTypePequod,
		AccessExpiresAt:  time.Now().UTC().Add(time.Hour),
		RefreshExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	_ = sessionRepo.Create(ctx, &domain.Session{
		ID:               "sess-jf",
		UserID:           u.ID,
		SessionType:      domain.SessionTypeJellyfin,
		AccessExpiresAt:  time.Now().UTC().Add(time.Hour),
		RefreshExpiresAt: time.Now().UTC().Add(time.Hour),
	})

	jfSessions, err := svc.ListActiveJellyfinSessions(ctx)
	if err != nil || len(jfSessions) != 1 {
		t.Fatalf("expected 1 active Jellyfin session, got %d err=%v", len(jfSessions), err)
	}

	// Non-owner cannot revoke session, admin can
	if err := svc.RevokeSession(ctx, 999, "sess-pequod", false); err != domain.ErrForbidden {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}

	// Disabling user via UpdateUser MUST revoke all user sessions
	disabled := true
	updated, err := svc.UpdateUser(ctx, u.ID, services.UpdateUserParams{IsDisabled: &disabled})
	if err != nil || !updated.IsDisabled {
		t.Fatalf("UpdateUser disable failed: %+v err=%v", updated, err)
	}
	remaining, _ := svc.ListUserSessions(ctx, u.ID)
	if len(remaining) != 0 {
		t.Fatalf("expected all sessions deleted when user disabled, got %d", len(remaining))
	}

	// ApproveUser
	u.IsApproved = false
	_ = userRepo.Update(ctx, u)
	approved, err := svc.ApproveUser(ctx, u.ID)
	if err != nil || !approved.IsApproved {
		t.Fatalf("ApproveUser failed: %+v err=%v", approved, err)
	}

	// Library access
	if err := svc.SetLibraryAccess(ctx, u.ID, false, []int64{3, 4}); err != nil {
		t.Fatalf("SetLibraryAccess failed: %v", err)
	}
	libs, err := svc.GetLibraryAccess(ctx, u.ID)
	if err != nil || len(libs) != 2 || libs[0] != 3 {
		t.Fatalf("unexpected library access: %v err=%v", libs, err)
	}

	// Invite CRUD
	inv, err := svc.CreateInvite(ctx, u.ID, services.CreateInviteParams{
		Email:          "new@example.com",
		Role:           domain.RoleUser,
		MaxUses:        2,
		ExpiresInHours: 12,
	})
	if err != nil || inv.Token == "" {
		t.Fatalf("CreateInvite failed: %+v err=%v", inv, err)
	}
	fetched, err := svc.GetInviteByToken(ctx, inv.Token)
	if err != nil || fetched.ID != inv.ID {
		t.Fatalf("GetInviteByToken failed: %+v err=%v", fetched, err)
	}
	if err := svc.RevokeInvite(ctx, inv.ID); err != nil {
		t.Fatalf("RevokeInvite failed: %v", err)
	}
	if _, err := svc.GetInviteByToken(ctx, inv.Token); err != domain.ErrInvalidInvite {
		t.Fatalf("expected ErrInvalidInvite after revoke, got %v", err)
	}

	// DeleteUser
	if err := svc.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	if _, err := svc.GetByID(ctx, u.ID); err != domain.ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestOAuthService_Flows(t *testing.T) {
	ctx := context.Background()

	// Spin up an offline mock OIDC / OAuth2 provider server
	var subOverride string
	var emailOverride string
	mux := http.NewServeMux()
	var serverURL string

	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 serverURL,
			"authorization_endpoint": serverURL + "/authorize",
			"token_endpoint":         serverURL + "/token",
			"userinfo_endpoint":      serverURL + "/userinfo",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":                subOverride,
			"preferred_username": "oidc_person",
			"name":               "OIDC Person",
			"email":              emailOverride,
			"picture":            "https://example.com/pic.png",
		})
	})
	mux.HandleFunc("/github/user", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":         123456,
			"login":      "gh_octocat",
			"name":       "Octo Cat",
			"email":      "",
			"avatar_url": "https://avatars.example.com/123",
		})
	})
	mux.HandleFunc("/github/emails", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"email": "secondary@example.com", "primary": false, "verified": true},
			{"email": "octo@example.com", "primary": true, "verified": true},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	serverURL = srv.URL

	cfg := &config.Config{
		PublicURL:        "https://pequod.local",
		RegistrationMode: domain.RegistrationModeInviteOnly,
		Mutex:            &sync.Mutex{},
		OAuth: config.OAuthConfig{
			GitHub: config.OAuthProviderConfig{
				Enabled:      true,
				ClientID:     "gh-client",
				ClientSecret: "gh-secret",
			},
			OIDC: config.OIDCProviderConfig{
				Enabled:      true,
				DisplayName:  "Keycloak",
				IssuerURL:    serverURL,
				ClientID:     "oidc-client",
				ClientSecret: "oidc-secret",
			},
		},
	}

	userRepo := newMockDUserRepo()
	oauthRepo := newMockDOAuthRepo()
	inviteRepo := newMockDInviteRepo()
	sessionRepo := newMockDSessionRepo()
	appPassRepo := newMockDAppPassRepo()
	activitySvc := services.NewActivityService(newMockDActivityRepo())
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, activitySvc, "oauth-test-secret")

	overrides := map[string]services.OAuthProviderEndpoints{
		"github": {
			AuthURL:     serverURL + "/authorize",
			TokenURL:    serverURL + "/token",
			UserInfoURL: serverURL + "/github/user",
			EmailsURL:   serverURL + "/github/emails",
		},
	}

	oauthSvc := services.NewOAuthServiceWithClient(cfg, userRepo, oauthRepo, inviteRepo, authSvc, activitySvc, srv.Client(), overrides)

	extractState := func(authURL string) string {
		parsed, err := url.Parse(authURL)
		if err != nil {
			t.Fatalf("invalid auth URL: %v", err)
		}
		return parsed.Query().Get("state")
	}

	t.Run("ListEnabledProviders and RedirectURL fallback", func(t *testing.T) {
		provs := oauthSvc.ListEnabledProviders()
		if len(provs) != 2 {
			t.Fatalf("expected 2 providers, got %d", len(provs))
		}
		authURL, err := oauthSvc.GetAuthURL(ctx, "oidc", "", nil)
		if err != nil {
			t.Fatalf("GetAuthURL failed: %v", err)
		}
		if !strings.Contains(authURL, url.QueryEscape("https://pequod.local/api/v1/auth/oauth/oidc/callback")) {
			t.Fatalf("expected fallback redirect URL in %s", authURL)
		}

		if _, err := oauthSvc.GetAuthURL(ctx, "google", "", nil); err != domain.ErrOAuthProviderDisabled {
			t.Fatalf("expected ErrOAuthProviderDisabled, got %v", err)
		}

		// Empty PublicURL & empty RedirectURL returns ErrInvalidInput
		oldPub := cfg.PublicURL
		cfg.PublicURL = ""
		if _, err := oauthSvc.GetAuthURL(ctx, "oidc", "", nil); err != domain.ErrInvalidInput {
			t.Fatalf("expected ErrInvalidInput when RedirectURL and PublicURL are empty, got %v", err)
		}
		cfg.PublicURL = oldPub
	})

	t.Run("CSRF state validation is single-use and checks provider", func(t *testing.T) {
		authURL, err := oauthSvc.GetAuthURL(ctx, "oidc", "", nil)
		if err != nil {
			t.Fatalf("GetAuthURL failed: %v", err)
		}
		state := extractState(authURL)

		// Wrong provider consumes/rejects state
		if _, err := oauthSvc.HandleCallback(ctx, "github", "code1", state); err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized on provider mismatch, got %v", err)
		}
		// Replay of consumed state fails
		if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code1", state); err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized on state replay, got %v", err)
		}
	})

	t.Run("invite_only rejects uninvited signup", func(t *testing.T) {
		subOverride = "oidc-uninvited-1"
		emailOverride = "uninvited@example.com"
		authURL, _ := oauthSvc.GetAuthURL(ctx, "oidc", "", nil)
		state := extractState(authURL)

		if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code-abc", state); err != domain.ErrInvalidInvite {
			t.Fatalf("expected ErrInvalidInvite in invite_only mode, got %v", err)
		}
	})

	t.Run("invite token creates approved OAuth user with libraries and logs them in on repeat", func(t *testing.T) {
		inv, _ := inviteRepo.Create(ctx, &domain.Invite{
			Token:       "oauth-inv-1",
			Email:       "invited-oidc@example.com",
			CreatedBy:   1,
			Role:        domain.RoleUser,
			Permissions: domain.DefaultUserPermissions(),
			LibraryIDs:  []int64{5, 6},
			MaxUses:     1,
		})
		subOverride = "oidc-sub-42"
		emailOverride = "invited-oidc@example.com"

		authURL, _ := oauthSvc.GetAuthURL(ctx, "oidc", inv.Token, nil)
		res, err := oauthSvc.HandleCallback(ctx, "oidc", "code-1", extractState(authURL))
		if err != nil {
			t.Fatalf("HandleCallback failed: %v", err)
		}
		if res.User == nil || res.Tokens == nil || res.PendingApproval || !res.User.IsApproved {
			t.Fatalf("unexpected OAuth invite callback result: %+v", res)
		}
		libs, _ := userRepo.GetLibraryAccess(ctx, res.User.ID)
		if len(libs) != 2 {
			t.Fatalf("expected 2 library IDs, got %v", libs)
		}

		// Repeat login via same linked identity without invite succeeds
		authURL2, _ := oauthSvc.GetAuthURL(ctx, "oidc", "", nil)
		res2, err := oauthSvc.HandleCallback(ctx, "oidc", "code-2", extractState(authURL2))
		if err != nil || res2.Tokens == nil || res2.User.ID != res.User.ID {
			t.Fatalf("repeat OAuth login failed: %+v err=%v", res2, err)
		}
	})

	t.Run("approval_required creates pending user without tokens", func(t *testing.T) {
		cfg.RegistrationMode = domain.RegistrationModeApprovalRequired
		defer func() { cfg.RegistrationMode = domain.RegistrationModeInviteOnly }()

		authURL, _ := oauthSvc.GetAuthURL(ctx, "github", "", nil)
		res, err := oauthSvc.HandleCallback(ctx, "github", "code-gh", extractState(authURL))
		if err != nil {
			t.Fatalf("HandleCallback github failed: %v", err)
		}
		if !res.PendingApproval || res.Tokens != nil || res.User.IsApproved {
			t.Fatalf("expected pending approval without tokens, got %+v", res)
		}
		if res.User.Email != "octo@example.com" {
			t.Fatalf("expected primary GitHub email octo@example.com, got %q", res.User.Email)
		}

		// Repeat login while still pending returns PendingApproval=true, no tokens
		authURL2, _ := oauthSvc.GetAuthURL(ctx, "github", "", nil)
		res2, err := oauthSvc.HandleCallback(ctx, "github", "code-gh2", extractState(authURL2))
		if err != nil || !res2.PendingApproval || res2.Tokens != nil {
			t.Fatalf("expected pending approval on repeat login, got %+v err=%v", res2, err)
		}
	})

	t.Run("account linking guard and UnlinkIdentity sole-auth-method guard", func(t *testing.T) {
		pw, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
		userWithPw, _ := userRepo.Create(ctx, &domain.User{
			Username:     "local_with_pw",
			PasswordHash: pw,
			Role:         domain.RoleUser,
			IsApproved:   true,
		})
		userNoPw, _ := userRepo.Create(ctx, &domain.User{
			Username:   "oauth_only",
			Role:       domain.RoleUser,
			IsApproved: true,
		})

		// Link oidc-sub-999 to userNoPw
		subOverride = "oidc-sub-999"
		emailOverride = "sole@example.com"
		linkURL, _ := oauthSvc.GetAuthURL(ctx, "oidc", "", &userNoPw.ID)
		res, err := oauthSvc.HandleCallback(ctx, "oidc", "code-link", extractState(linkURL))
		if err != nil || !res.Linked {
			t.Fatalf("link failed: %+v err=%v", res, err)
		}

		// Attempt to link the same oidc-sub-999 to userWithPw -> MUST reject!
		conflictURL, _ := oauthSvc.GetAuthURL(ctx, "oidc", "", &userWithPw.ID)
		if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code-conflict", extractState(conflictURL)); err != domain.ErrUserAlreadyExists {
			t.Fatalf("expected ErrUserAlreadyExists on cross-user OAuth conflict, got %v", err)
		}

		// Unlink sole auth method on userNoPw -> MUST reject with ErrInvalidInput
		if err := oauthSvc.UnlinkIdentity(ctx, userNoPw.ID, "oidc"); err != domain.ErrInvalidInput {
			t.Fatalf("expected ErrInvalidInput when unlinking sole auth method, got %v", err)
		}

		// Link oidc-sub-888 to userWithPw, then unlink -> succeeds because user has a PasswordHash
		subOverride = "oidc-sub-888"
		linkURL2, _ := oauthSvc.GetAuthURL(ctx, "oidc", "", &userWithPw.ID)
		if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code-link2", extractState(linkURL2)); err != nil {
			t.Fatalf("link to userWithPw failed: %v", err)
		}
		idents, err := oauthSvc.GetUserIdentities(ctx, userWithPw.ID)
		if err != nil || len(idents) != 1 {
			t.Fatalf("expected 1 identity, got %d err=%v", len(idents), err)
		}
		if err := oauthSvc.UnlinkIdentity(ctx, userWithPw.ID, "oidc"); err != nil {
			t.Fatalf("UnlinkIdentity failed when user has password: %v", err)
		}
	})
}
