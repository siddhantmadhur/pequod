package services_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/services"
)

func setupRealServicesDB(t *testing.T) (
	services.AuthService,
	services.UserService,
	services.OAuthService,
	services.LibraryService,
	*config.Config,
	func(name, path, mediaType string, ownerID int64) *domain.MediaLibrary,
	func(libID int64, title, filePath string) *domain.MediaItem,
) {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.InitDB(dir)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cfg := &config.Config{
		Port:             8080,
		ServerID:         domain.NewUUID(),
		ServerName:       "Challenger Test",
		PublicURL:        "http://localhost:8080",
		JellyfinBasePath: "/jellyfin",
		RegistrationMode: domain.RegistrationModeInviteOnly,
		FinishedWizard:   true,
		PersistentDir:    dir,
		CacheDir:         dir,
		Mutex:            &sync.Mutex{},
	}
	cfg.ApplyDefaults()

	userRepo := sqlite.NewUserRepository(db)
	sessionRepo := sqlite.NewSessionRepository(db)
	appPassRepo := sqlite.NewAppPasswordRepository(db)
	inviteRepo := sqlite.NewInviteRepository(db)
	oauthRepo := sqlite.NewOAuthRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	stateRepo := sqlite.NewUserMediaStateRepository(db)
	colRepo := sqlite.NewCollectionRepository(db)
	plRepo := sqlite.NewPlaylistRepository(db)
	actRepo := sqlite.NewActivityRepository(db)

	actSvc := services.NewActivityService(actRepo)
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, actSvc, "challenger-secret-key-32bytes!!")
	userSvc := services.NewUserService(userRepo, inviteRepo, sessionRepo, actSvc)
	oauthSvc := services.NewOAuthService(cfg, userRepo, oauthRepo, inviteRepo, authSvc, actSvc)
	libSvc := services.NewLibraryService(libRepo, itemRepo, streamRepo, artworkRepo, stateRepo, colRepo, plRepo, userRepo, nil, nil)

	ctx := context.Background()
	createLib := func(name, path, mediaType string, ownerID int64) *domain.MediaLibrary {
		lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
			UUID:        domain.NewUUID(),
			Name:        name,
			DevicePath:  path,
			MediaType:   mediaType,
			OwnerID:     ownerID,
			ScanEnabled: true,
			CreatedAt:   time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("libRepo.Create: %v", err)
		}
		return lib
	}
	createMovie := func(libID int64, title, filePath string) *domain.MediaItem {
		item, err := itemRepo.Upsert(ctx, &domain.MediaItem{
			UUID:      domain.NewUUID(),
			LibraryID: libID,
			MediaType: domain.MediaTypeMovie,
			Title:     title,
			SortTitle: strings.ToLower(title),
			FilePath:  filePath,
			AddedAt:   time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("itemRepo.Upsert: %v", err)
		}
		return item
	}

	return authSvc, userSvc, oauthSvc, libSvc, cfg, createLib, createMovie
}

func TestChallenger_ConcurrentInviteRedemptionPastMaxUses(t *testing.T) {
	authSvc, userSvc, _, _, _, _, _ := setupRealServicesDB(t)
	ctx := context.Background()

	admin, err := authSvc.CreateUser(ctx, nil, "admin", "AdminPass123!", domain.RoleAdmin, true)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}

	const maxUses = 3
	const goroutines = 15
	inv, err := userSvc.CreateInvite(ctx, admin.ID, services.CreateInviteParams{
		Role:           domain.RoleUser,
		MaxUses:        maxUses,
		ExpiresInHours: 24,
	})
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	var successes atomic.Int32
	var expiredErrs atomic.Int32
	var otherErrs atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			uname := fmt.Sprintf("user_%02d", idx)
			_, _, regErr := authSvc.RegisterWithInvite(ctx, inv.Token, uname, "StrongPass123!", uname, uname+"@example.com")
			if regErr == nil {
				successes.Add(1)
			} else if errors.Is(regErr, domain.ErrInviteExpired) {
				expiredErrs.Add(1)
			} else {
				t.Logf("unexpected error for %s: %v", uname, regErr)
				otherErrs.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if successes.Load() != maxUses {
		t.Fatalf("expected exactly %d successful invite redemptions, got %d (expired=%d, other=%d)",
			maxUses, successes.Load(), expiredErrs.Load(), otherErrs.Load())
	}
	if otherErrs.Load() != 0 {
		t.Fatalf("expected 0 non-ErrInviteExpired errors, got %d", otherErrs.Load())
	}
}

func TestChallenger_ExpiredInviteAndStateReplayAndOAuthTakeover(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.InitDB(dir)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer db.Close()

	// Mock OAuth provider
	var subject string
	var email string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-123",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                subject,
				"preferred_username": "oauthuser",
				"name":               "OAuth User",
				"email":              email,
			})
		}
	}))
	defer idp.Close()

	cfg := &config.Config{
		Port:             8080,
		ServerID:         domain.NewUUID(),
		PublicURL:        "http://localhost:8080",
		RegistrationMode: domain.RegistrationModeInviteOnly,
		FinishedWizard:   true,
		PersistentDir:    dir,
		CacheDir:         dir,
		Mutex:            &sync.Mutex{},
		OAuth: config.OAuthConfig{
			OIDC: config.OIDCProviderConfig{
				Enabled:      true,
				DisplayName:  "MockOIDC",
				IssuerURL:    idp.URL,
				ClientID:     "cid",
				ClientSecret: "csec",
			},
		},
	}
	cfg.ApplyDefaults()

	userRepo := sqlite.NewUserRepository(db)
	sessionRepo := sqlite.NewSessionRepository(db)
	appPassRepo := sqlite.NewAppPasswordRepository(db)
	inviteRepo := sqlite.NewInviteRepository(db)
	oauthRepo := sqlite.NewOAuthRepository(db)
	actSvc := services.NewActivityService(sqlite.NewActivityRepository(db))
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, actSvc, "secret-key-for-oauth-test-123456")

	oauthSvc := services.NewOAuthServiceWithClient(cfg, userRepo, oauthRepo, inviteRepo, authSvc, actSvc, idp.Client(), map[string]services.OAuthProviderEndpoints{
		"oidc": {
			AuthURL:     idp.URL + "/auth",
			TokenURL:    idp.URL + "/token",
			UserInfoURL: idp.URL + "/userinfo",
		},
	})

	ctx := context.Background()
	u1, err := authSvc.CreateUser(ctx, nil, "victim", "VictimPass123!", domain.RoleAdmin, true)
	if err != nil {
		t.Fatalf("CreateUser u1: %v", err)
	}
	u2, err := authSvc.CreateUser(ctx, u1, "attacker", "AttackerPass123!", domain.RoleUser, false)
	if err != nil {
		t.Fatalf("CreateUser u2: %v", err)
	}

	// 1. Expired invite rejection
	past := time.Now().UTC().Add(-1 * time.Minute)
	expInv, err := inviteRepo.Create(ctx, &domain.Invite{
		Token:     "expired-tok-1",
		CreatedBy: u1.ID,
		Role:      domain.RoleUser,
		MaxUses:   5,
		ExpiresAt: &past,
		CreatedAt: time.Now().UTC().Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Create expired invite: %v", err)
	}
	if _, _, err := authSvc.RegisterWithInvite(ctx, expInv.Token, "newbie", "NewbiePass123!", "", ""); !errors.Is(err, domain.ErrInviteExpired) {
		t.Fatalf("expected ErrInviteExpired, got %v", err)
	}

	// 2. Uninvited OAuth in invite_only mode -> ErrInvalidInvite
	subject = "sub-uninvited"
	email = "uninvited@example.com"
	authURL, err := oauthSvc.GetAuthURL(ctx, "oidc", "", nil)
	if err != nil {
		t.Fatalf("GetAuthURL: %v", err)
	}
	parsed, _ := url.Parse(authURL)
	state := parsed.Query().Get("state")

	if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code-1", state); !errors.Is(err, domain.ErrInvalidInvite) {
		t.Fatalf("expected ErrInvalidInvite for uninvited OAuth in invite_only mode, got %v", err)
	}
	// 3. CSRF state replay must fail
	if _, err := oauthSvc.HandleCallback(ctx, "oidc", "code-1", state); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on CSRF state replay, got %v", err)
	}

	// 4. Cross-user OAuth takeover check
	subject = "sub-victim"
	email = "victim@example.com"
	linkURL1, err := oauthSvc.GetAuthURL(ctx, "oidc", "", &u1.ID)
	if err != nil {
		t.Fatalf("GetAuthURL link u1: %v", err)
	}
	p1, _ := url.Parse(linkURL1)
	if res, err := oauthSvc.HandleCallback(ctx, "oidc", "c1", p1.Query().Get("state")); err != nil || !res.Linked {
		t.Fatalf("u1 link failed: res=%+v err=%v", res, err)
	}

	linkURL2, err := oauthSvc.GetAuthURL(ctx, "oidc", "", &u2.ID)
	if err != nil {
		t.Fatalf("GetAuthURL link u2: %v", err)
	}
	p2, _ := url.Parse(linkURL2)
	if _, err := oauthSvc.HandleCallback(ctx, "oidc", "c2", p2.Query().Get("state")); !errors.Is(err, domain.ErrUserAlreadyExists) {
		t.Fatalf("expected ErrUserAlreadyExists on cross-user OAuth takeover attempt, got %v", err)
	}

	// 5. Unlinking sole auth method (OAuth-only user with no PasswordHash)
	inv, err := inviteRepo.Create(ctx, &domain.Invite{
		Token:       "oauth-only-inv",
		CreatedBy:   u1.ID,
		Role:        domain.RoleUser,
		Permissions: domain.DefaultUserPermissions(),
		MaxUses:     1,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Create invite: %v", err)
	}
	subject = "sub-oauth-only"
	email = "only@example.com"
	regURL, err := oauthSvc.GetAuthURL(ctx, "oidc", inv.Token, nil)
	if err != nil {
		t.Fatalf("GetAuthURL invite: %v", err)
	}
	pr, _ := url.Parse(regURL)
	regRes, err := oauthSvc.HandleCallback(ctx, "oidc", "c3", pr.Query().Get("state"))
	if err != nil || regRes.User == nil {
		t.Fatalf("HandleCallback invite signup failed: %v", err)
	}
	if err := oauthSvc.UnlinkIdentity(ctx, regRes.User.ID, "oidc"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when unlinking sole auth method, got %v", err)
	}
}

func TestChallenger_CollectionAndPlaylistLibraryACLBypass(t *testing.T) {
	authSvc, userSvc, _, libSvc, _, createLib, createMovie := setupRealServicesDB(t)
	ctx := context.Background()

	admin, err := authSvc.CreateUser(ctx, nil, "admin", "AdminPass123!", domain.RoleAdmin, true)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	libSecret := createLib("Secret Movies", t.TempDir(), domain.LibraryTypeMovies, admin.ID)
	libAllowed := createLib("Allowed Movies", t.TempDir(), domain.LibraryTypeMovies, admin.ID)

	secretMovie := createMovie(libSecret.ID, "Classified Movie", "/tmp/secret.mp4")
	allowedMovie := createMovie(libAllowed.ID, "Public Movie", "/tmp/public.mp4")

	restrictedPerms := domain.DefaultUserPermissions()
	restrictedPerms.AllLibraries = false
	bob, err := userSvc.CreateUser(ctx, services.CreateUserParams{
		Username:    "bob",
		Password:    "BobPass123!",
		Role:        domain.RoleUser,
		Permissions: &restrictedPerms,
		LibraryIDs:  []int64{libAllowed.ID},
	})
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}

	// Verify Bob CANNOT access secretMovie via GetItem
	if _, err := libSvc.GetItem(ctx, bob, secretMovie.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden on GetItem for secretMovie, got %v", err)
	}

	// Probe 1: Bob creates a playlist referencing secretMovie.ID directly
	pl, err := libSvc.CreatePlaylist(ctx, bob, "Leak Playlist", "video", []int64{secretMovie.ID, allowedMovie.ID})
	if err == nil {
		_, items, getErr := libSvc.GetPlaylist(ctx, bob, pl.ID)
		if getErr == nil {
			for _, it := range items {
				if it.ID == secretMovie.ID {
					t.Errorf("ACL BYPASS (Playlist): restricted user Bob retrieved secretMovie (id=%d, library_id=%d) via CreatePlaylist/GetPlaylist", it.ID, it.LibraryID)
				}
			}
		}
	}

	// Probe 2: Admin creates a collection containing both movies, Bob reads it
	col, err := libSvc.CreateCollection(ctx, admin, "Mixed Collection", "", []int64{secretMovie.ID, allowedMovie.ID})
	if err != nil {
		t.Fatalf("admin CreateCollection: %v", err)
	}
	_, colItems, err := libSvc.GetCollection(ctx, bob, col.ID)
	if err == nil {
		for _, it := range colItems {
			if it.ID == secretMovie.ID {
				t.Errorf("ACL BYPASS (Collection): GetCollection does not enforce user library ACLs (exposed secretMovie id=%d, library_id=%d)", it.ID, it.LibraryID)
			}
		}
	}
}
