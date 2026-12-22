package jellyfin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/server"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type challengerFullEnv struct {
	srv            *server.Server
	ts             *httptest.Server
	authSvc        services.AuthService
	userSvc        services.UserService
	libSvc         services.LibraryService
	mediaSvc       services.MediaService
	admin          *domain.User
	adminJWT       string
	adminJFToken   string
	adminAppPassID int64
	bob            *domain.User
	bobJWT         string
	bobJFToken     string
	bobAppPassID   int64
	pendingUser    *domain.User
	pendingJWT     string
	movieLib       *domain.MediaLibrary
	seriesLib      *domain.MediaLibrary
	movie          *domain.MediaItem
	ep1            *domain.MediaItem
}

func setupChallengerFullEnv(t *testing.T) *challengerFullEnv {
	t.Helper()
	requireFFmpeg(t)

	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	cacheDir := filepath.Join(tmpDir, "cache")
	moviesDir := filepath.Join(tmpDir, "media", "movies")
	seriesDir := filepath.Join(tmpDir, "media", "series")

	cfg := &config.Config{
		Port:             8080,
		ServerID:         domain.NewUUID(),
		ServerName:       "Challenger Server",
		PublicURL:        "http://localhost:8080",
		JellyfinBasePath: "/jellyfin",
		RegistrationMode: domain.RegistrationModeApprovalRequired,
		FinishedWizard:   true,
		PersistentDir:    dataDir,
		CacheDir:         cacheDir,
		Mutex:            &sync.Mutex{},
	}
	cfg.ApplyDefaults()

	db, err := sqlite.InitDB(dataDir)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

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
	dpRepo := sqlite.NewDisplayPreferenceRepository(db)

	actSvc := services.NewActivityService(actRepo)
	serverSvc := services.NewServerService(cfg)
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, actSvc, "challenger-full-env-secret-key!!")
	userSvc := services.NewUserService(userRepo, inviteRepo, sessionRepo, actSvc)
	oauthSvc := services.NewOAuthService(cfg, userRepo, oauthRepo, inviteRepo, authSvc, actSvc)
	imageSvc := services.NewImageService(artworkRepo, cacheDir)
	scannerSvc := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imageSvc, actSvc, &noopMetadataClient{})
	libSvc := services.NewLibraryService(libRepo, itemRepo, streamRepo, artworkRepo, stateRepo, colRepo, plRepo, userRepo, scannerSvc, nil)
	mediaSvc := services.NewMediaService(itemRepo, streamRepo, userRepo, actSvc, cfg)
	t.Cleanup(func() { mediaSvc.StopAllSessions() })

	srv := server.New(server.ServerParams{
		Config:          cfg,
		AuthService:     authSvc,
		OAuthService:    oauthSvc,
		UserService:     userSvc,
		ActivityService: actSvc,
		ServerService:   serverSvc,
		LibraryService:  libSvc,
		MediaService:    mediaSvc,
		ImageService:    imageSvc,
		ScannerService:  scannerSvc,
		DisplayPrefRepo: dpRepo,
	})
	ts := httptest.NewServer(srv.Echo)
	t.Cleanup(ts.Close)

	ctx := context.Background()
	admin, err := authSvc.CreateUser(ctx, nil, "admin", "PrimaryAdmin123!", domain.RoleAdmin, true)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	adminTokens, err := authSvc.Login(ctx, "admin", "PrimaryAdmin123!", "web", "Browser", "Pequod", "1.0")
	if err != nil {
		t.Fatalf("Login admin: %v", err)
	}
	adminAP, err := authSvc.CreateAppPassword(ctx, admin.ID, "AdminJF", "AdminAppPass123!")
	if err != nil {
		t.Fatalf("CreateAppPassword admin: %v", err)
	}
	_, _, adminJF, err := authSvc.AuthenticateJellyfin(ctx, "admin", adminAP.PlaintextPassword, "dev-admin", "TV", "Swiftfin", "1.0", "127.0.0.1")
	if err != nil {
		t.Fatalf("AuthenticateJellyfin admin: %v", err)
	}

	// Synthetic media
	movieVideo := filepath.Join(moviesDir, "Secret Movie (2024)", "Secret Movie (2024).mp4")
	createSyntheticVideo(t, movieVideo, 4)
	createTestPNG(t, filepath.Join(moviesDir, "Secret Movie (2024)", "poster.png"), 200, 300)

	ep1Path := filepath.Join(seriesDir, "Public Show", "Season 1", "Public Show S01E01.mp4")
	createSyntheticVideo(t, ep1Path, 4)

	movieLib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		UUID: domain.NewUUID(), Name: "Secret Movies", DevicePath: moviesDir, MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID, ScanEnabled: true, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create movieLib: %v", err)
	}
	seriesLib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		UUID: domain.NewUUID(), Name: "Public Series", DevicePath: seriesDir, MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create seriesLib: %v", err)
	}
	if err := scannerSvc.ScanLibrary(ctx, movieLib); err != nil {
		t.Fatalf("ScanLibrary movieLib: %v", err)
	}
	if err := scannerSvc.ScanLibrary(ctx, seriesLib); err != nil {
		t.Fatalf("ScanLibrary seriesLib: %v", err)
	}

	movies, _, _ := libSvc.QueryItems(ctx, admin, repository.ItemFilter{LibraryID: &movieLib.ID, MediaTypes: []string{domain.MediaTypeMovie}, Recursive: true})
	eps, _, _ := libSvc.QueryItems(ctx, admin, repository.ItemFilter{LibraryID: &seriesLib.ID, MediaTypes: []string{domain.MediaTypeEpisode}, Recursive: true})
	if len(movies) != 1 || len(eps) != 1 {
		t.Fatalf("expected 1 movie and 1 ep, got %d and %d", len(movies), len(eps))
	}

	// Bob: restricted to seriesLib ONLY
	bobPerms := domain.DefaultUserPermissions()
	bobPerms.AllLibraries = false
	bob, err := userSvc.CreateUser(ctx, services.CreateUserParams{
		Username:    "bob",
		Password:    "PrimaryBob123!",
		Role:        domain.RoleUser,
		Permissions: &bobPerms,
		LibraryIDs:  []int64{seriesLib.ID},
	})
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	bobTokens, err := authSvc.Login(ctx, "bob", "PrimaryBob123!", "web", "Browser", "Pequod", "1.0")
	if err != nil {
		t.Fatalf("Login bob: %v", err)
	}
	bobAP, err := authSvc.CreateAppPassword(ctx, bob.ID, "BobJF", "BobAppPass123!")
	if err != nil {
		t.Fatalf("CreateAppPassword bob: %v", err)
	}
	_, _, bobJF, err := authSvc.AuthenticateJellyfin(ctx, "bob", bobAP.PlaintextPassword, "dev-bob", "Phone", "JF", "1.0", "127.0.0.1")
	if err != nil {
		t.Fatalf("AuthenticateJellyfin bob: %v", err)
	}

	// Pending (unapproved) user with a previously issued token (e.g., approved when logged in, then unapproved, or pending user created directly)
	pendingUser, err := userRepo.Create(ctx, &domain.User{
		UUID:        domain.NewUUID(),
		Username:    "pending",
		Role:        domain.RoleUser,
		IsApproved:  true,
		IsDisabled:  false,
		Permissions: domain.DefaultUserPermissions(),
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Create pendingUser: %v", err)
	}
	pendingTokens, err := authSvc.IssueTokensForUser(ctx, pendingUser, "web", "Browser", "Pequod", "1.0")
	if err != nil {
		t.Fatalf("IssueTokensForUser pending: %v", err)
	}
	pendingUser.IsApproved = false
	if err := userRepo.Update(ctx, pendingUser); err != nil {
		t.Fatalf("Update pendingUser: %v", err)
	}

	return &challengerFullEnv{
		srv:            srv,
		ts:             ts,
		authSvc:        authSvc,
		userSvc:        userSvc,
		libSvc:         libSvc,
		mediaSvc:       mediaSvc,
		admin:          admin,
		adminJWT:       adminTokens.AccessToken,
		adminJFToken:   adminJF,
		adminAppPassID: adminAP.AppPassword.ID,
		bob:            bob,
		bobJWT:         bobTokens.AccessToken,
		bobJFToken:     bobJF,
		bobAppPassID:   bobAP.AppPassword.ID,
		pendingUser:    pendingUser,
		pendingJWT:     pendingTokens.AccessToken,
		movieLib:       movieLib,
		seriesLib:      seriesLib,
		movie:          &movies[0],
		ep1:            &eps[0],
	}
}

func doHTTPReq(t *testing.T, method, url string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestChallenger_AuthMiddlewareAndAdminAndPathTraversalGuards(t *testing.T) {
	env := setupChallengerFullEnv(t)

	// 1. Primary password rejected on /jellyfin/Users/AuthenticateByName
	resp, _ := doHTTPReq(t, http.MethodPost, env.ts.URL+"/jellyfin/Users/AuthenticateByName", map[string]string{
		"Username": "admin",
		"Pw":       "PrimaryAdmin123!",
	}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("primary password on AuthenticateByName: expected 401, got %d", resp.StatusCode)
	}

	// 2. Query ?token= MUST NOT bypass RequireAuth on /api/v1/items, /api/v1/users/me, /api/v1/admin/users
	for _, p := range []string{"/api/v1/items", "/api/v1/users/me", "/api/v1/admin/users"} {
		r, _ := doHTTPReq(t, http.MethodGet, env.ts.URL+p+"?token="+env.adminJWT, nil, nil)
		if r.StatusCode != http.StatusUnauthorized {
			t.Fatalf("query ?token= on %s: expected 401, got %d", p, r.StatusCode)
		}
	}

	// 3. Unapproved (pending) user: allowed /api/v1/users/me (200), rejected (403) on /api/v1/items, /api/v1/media/*/playback, /api/v1/media/*/direct/stream
	r, _ := doHTTPReq(t, http.MethodGet, env.ts.URL+"/api/v1/users/me", nil, map[string]string{"Authorization": "Bearer " + env.pendingJWT})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("pending user GET /users/me: expected 200, got %d", r.StatusCode)
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/items"},
		{http.MethodPost, fmt.Sprintf("/api/v1/media/%d/playback", env.ep1.ID)},
		{http.MethodGet, fmt.Sprintf("/api/v1/media/%d/direct/stream?token=%s", env.ep1.ID, env.pendingJWT)},
	} {
		r, _ := doHTTPReq(t, tc.method, env.ts.URL+tc.path, nil, map[string]string{"Authorization": "Bearer " + env.pendingJWT})
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("pending user %s %s: expected 403, got %d", tc.method, tc.path, r.StatusCode)
		}
	}

	// 4. Non-admin (bob) blocked from /api/v1/admin/*, /api/v1/server/folders, /jellyfin/Library/Refresh, /jellyfin/Environment/DirectoryContents
	for _, tc := range []struct {
		method string
		path   string
		hdr    map[string]string
	}{
		{http.MethodGet, "/api/v1/admin/users", map[string]string{"Authorization": "Bearer " + env.bobJWT}},
		{http.MethodGet, "/api/v1/admin/invites", map[string]string{"Authorization": "Bearer " + env.bobJWT}},
		{http.MethodGet, "/api/v1/admin/streaming/sessions", map[string]string{"Authorization": "Bearer " + env.bobJWT}},
		{http.MethodGet, "/api/v1/server/folders?directory=/", map[string]string{"Authorization": "Bearer " + env.bobJWT}},
		{http.MethodPost, "/jellyfin/Library/Refresh", map[string]string{"X-Emby-Token": env.bobJFToken}},
		{http.MethodGet, "/jellyfin/Environment/DirectoryContents?path=/", map[string]string{"X-Emby-Token": env.bobJFToken}},
	} {
		r, _ := doHTTPReq(t, tc.method, env.ts.URL+tc.path, nil, tc.hdr)
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("non-admin %s %s: expected 403, got %d", tc.method, tc.path, r.StatusCode)
		}
	}

	// 5. Path traversal probes on direct play, images, SPA
	r, body := doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/api/v1/media/%d/direct/..%%2f..%%2f..%%2fetc%%2fpasswd?token=%s", env.ts.URL, env.ep1.ID, env.bobJWT), nil, nil)
	if r.StatusCode == http.StatusOK && strings.Contains(string(body), "root:") {
		t.Fatalf("PATH TRAVERSAL on /api/v1/media/:id/direct/:fileName!")
	}
	r, body = doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/api/v1/media/%d/images/..%%2f..%%2fetc%%2fpasswd", env.ts.URL, env.ep1.ID), nil, nil)
	if r.StatusCode == http.StatusOK && strings.Contains(string(body), "root:") {
		t.Fatalf("PATH TRAVERSAL on /api/v1/media/:id/images/:type!")
	}
	r, body = doHTTPReq(t, http.MethodGet, env.ts.URL+"/assets/../../etc/passwd", nil, nil)
	if r.StatusCode == http.StatusOK && strings.Contains(string(body), "root:") {
		t.Fatalf("PATH TRAVERSAL on SPA route!")
	}
	// Disabled user blocked immediately on native & Jellyfin
	disabled := true
	if _, err := env.userSvc.UpdateUser(context.Background(), env.pendingUser.ID, services.UpdateUserParams{IsDisabled: &disabled}); err != nil {
		t.Fatalf("UpdateUser disable: %v", err)
	}
	r, _ = doHTTPReq(t, http.MethodGet, env.ts.URL+"/api/v1/users/me", nil, map[string]string{"Authorization": "Bearer " + env.pendingJWT})
	if r.StatusCode != http.StatusForbidden && r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("disabled user /users/me: expected 401/403, got %d", r.StatusCode)
	}
}

func TestChallenger_ExistingWebSocketSurvivesRevocationAndUserDisable(t *testing.T) {
	env := setupChallengerFullEnv(t)

	wsURL := "ws" + strings.TrimPrefix(env.ts.URL, "http") + "/jellyfin/socket?api_key=" + env.bobJFToken
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v (resp=%v)", err, resp)
	}
	defer conn.Close()

	// Read initial ForceKeepAlive
	var initMsg map[string]any
	if err := conn.ReadJSON(&initMsg); err != nil {
		t.Fatalf("ReadJSON initial: %v", err)
	}

	// Revoke Bob's App Password!
	if err := env.authSvc.RevokeAppPassword(context.Background(), env.bob.ID, env.bobAppPassID); err != nil {
		t.Fatalf("RevokeAppPassword: %v", err)
	}

	// REST endpoint rejects immediately
	r, _ := doHTTPReq(t, http.MethodGet, env.ts.URL+"/jellyfin/Users/Me", nil, map[string]string{"X-Emby-Token": env.bobJFToken})
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revocation on /Users/Me, got %d", r.StatusCode)
	}

	// Probe: does the ALREADY-OPEN WebSocket terminate or keep servicing KeepAlive?
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := conn.WriteJSON(map[string]any{"MessageType": "KeepAlive"}); err == nil {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var pong map[string]any
		if readErr := conn.ReadJSON(&pong); readErr == nil {
			t.Errorf("SESSION REVOCATION BYPASS: existing /jellyfin/socket WebSocket stayed open and responded %v AFTER app password revocation", pong)
		}
	}
}

func TestChallenger_HLSSessionAliasAndStreamACLBypass(t *testing.T) {
	env := setupChallengerFullEnv(t)

	// Admin starts an HLS transcode of secret movie with predictable PlaySessionId="admin-secret-play-1"
	adminM3U8URL := fmt.Sprintf("%s/jellyfin/Videos/%s/master.m3u8?PlaySessionId=admin-secret-play-1&api_key=%s",
		env.ts.URL, domain.NormalizeUUID(env.movie.UUID), env.adminJFToken)
	r, body := doHTTPReq(t, http.MethodGet, adminM3U8URL, nil, nil)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("admin master.m3u8 failed (%d): %s", r.StatusCode, string(body))
	}

	// Verify Bob CANNOT access secret movie via normal PlaybackInfo or DirectStream
	r, _ = doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/jellyfin/Items/%s/PlaybackInfo", env.ts.URL, domain.NormalizeUUID(env.movie.UUID)), nil, map[string]string{"X-Emby-Token": env.bobJFToken})
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for Bob on secret movie PlaybackInfo, got %d", r.StatusCode)
	}

	// Probe 1: Bob uses his ALLOWED episode UUID in the path, but passes Admin's PlaySessionId="admin-secret-play-1"!
	bobBypassURL := fmt.Sprintf("%s/jellyfin/Videos/%s/master.m3u8?PlaySessionId=admin-secret-play-1&api_key=%s",
		env.ts.URL, domain.NormalizeUUID(env.ep1.UUID), env.bobJFToken)
	r, body = doHTTPReq(t, http.MethodGet, bobBypassURL, nil, nil)
	if r.StatusCode == http.StatusOK {
		t.Errorf("ACL BYPASS (Jellyfin HLS PlaySessionId): Bob obtained master.m3u8 for Admin's secret movie session using allowed ep1 UUID:\n%s", string(body))
	}

	// Probe 2: Bob fetches HLS segment 0 directly via Admin's PlaySessionId alias (even without matching itemId or user)!
	segURL := fmt.Sprintf("%s/jellyfin/Videos/%s/hls1/admin-secret-play-1/0.ts?api_key=%s",
		env.ts.URL, domain.NormalizeUUID(env.ep1.UUID), env.bobJFToken)
	r, segBody := doHTTPReq(t, http.MethodGet, segURL, nil, nil)
	if r.StatusCode == http.StatusOK && len(segBody) > 0 {
		t.Errorf("ACL BYPASS (Jellyfin HLS Segment): Bob downloaded %d bytes of Admin's secret movie TS segment!", len(segBody))
	}

	// Probe 3: Bob kills Admin's active transcode session via DeleteActiveEncodings!
	r, _ = doHTTPReq(t, http.MethodDelete, env.ts.URL+"/jellyfin/Videos/ActiveEncodings?PlaySessionId=admin-secret-play-1", nil, map[string]string{"X-Emby-Token": env.bobJFToken})
	if r.StatusCode == http.StatusNoContent {
		// Check if admin's session was actually killed!
		if len(env.mediaSvc.GetAllSessions()) == 0 {
			t.Errorf("AUTHORIZATION BYPASS (DeleteActiveEncodings): restricted user Bob terminated Admin's active transcode session!")
		}
	}
}

func TestChallenger_HTTPCollectionsAndPlaylistsACLBypass(t *testing.T) {
	env := setupChallengerFullEnv(t)

	// 1. Bob creates a native collection with Admin's secret movie ID
	r, body := doHTTPReq(t, http.MethodPost, env.ts.URL+"/api/v1/collections", map[string]any{
		"name":     "BobLeakCol",
		"item_ids": []int64{env.movie.ID},
	}, map[string]string{"Authorization": "Bearer " + env.bobJWT})
	if r.StatusCode == http.StatusCreated {
		var col domain.Collection
		_ = json.Unmarshal(body, &col)
		r2, body2 := doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/api/v1/collections/%d", env.ts.URL, col.ID), nil, map[string]string{"Authorization": "Bearer " + env.bobJWT})
		if r2.StatusCode == http.StatusOK && strings.Contains(string(body2), env.movie.Title) {
			t.Errorf("ACL BYPASS (/api/v1/collections): Bob accessed secret movie %q via collection %d: %s", env.movie.Title, col.ID, string(body2))
		}
		// Also via Jellyfin /Items?ParentId=<colUUID>
		r3, body3 := doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/jellyfin/Items?ParentId=%s", env.ts.URL, domain.NormalizeUUID(col.UUID)), nil, map[string]string{"X-Emby-Token": env.bobJFToken})
		if r3.StatusCode == http.StatusOK && strings.Contains(string(body3), env.movie.Title) {
			t.Errorf("ACL BYPASS (/jellyfin/Items?ParentId=collection): Bob accessed secret movie %q via Jellyfin collection query!", env.movie.Title)
		}
	}

	// 2. Bob creates a native playlist with Admin's secret movie ID
	r, body = doHTTPReq(t, http.MethodPost, env.ts.URL+"/api/v1/playlists", map[string]any{
		"name":       "BobLeakPL",
		"media_type": "video",
		"item_ids":   []int64{env.movie.ID},
	}, map[string]string{"Authorization": "Bearer " + env.bobJWT})
	if r.StatusCode == http.StatusCreated {
		var pl domain.Playlist
		_ = json.Unmarshal(body, &pl)
		r2, body2 := doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/api/v1/playlists/%d", env.ts.URL, pl.ID), nil, map[string]string{"Authorization": "Bearer " + env.bobJWT})
		if r2.StatusCode == http.StatusOK && strings.Contains(string(body2), env.movie.Title) {
			t.Errorf("ACL BYPASS (/api/v1/playlists): Bob accessed secret movie %q via playlist %d: %s", env.movie.Title, pl.ID, string(body2))
		}
		r3, body3 := doHTTPReq(t, http.MethodGet, fmt.Sprintf("%s/jellyfin/Playlists/%s/Items", env.ts.URL, domain.NormalizeUUID(pl.UUID)), nil, map[string]string{"X-Emby-Token": env.bobJFToken})
		if r3.StatusCode == http.StatusOK && strings.Contains(string(body3), env.movie.Title) {
			t.Errorf("ACL BYPASS (/jellyfin/Playlists/:id/Items): Bob accessed secret movie %q via Jellyfin playlist!", env.movie.Title)
		}
	}
}
