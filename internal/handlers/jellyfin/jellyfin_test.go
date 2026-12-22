package jellyfin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/handlers/jellyfin"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/services"
	"github.com/siddhantmadhur/pequod/pkg/content"
)

type noopMetadataClient struct{}

func (n *noopMetadataClient) IsEnabled() bool { return false }
func (n *noopMetadataClient) Authenticate() bool { return false }
func (n *noopMetadataClient) Fetch(content.FetchParams, any) error { return nil }
func (n *noopMetadataClient) SearchMovies(content.SearchParam) (content.MovieSearchResponse, error) {
	return content.MovieSearchResponse{}, nil
}
func (n *noopMetadataClient) SearchShows(content.SearchParam) (content.ShowSearchResponse, error) {
	return content.ShowSearchResponse{}, nil
}
func (n *noopMetadataClient) GetMovieDetails(int) (content.Movie, error) {
	return content.Movie{}, nil
}
func (n *noopMetadataClient) GetShowDetails(int) (content.Show, error) {
	return content.Show{}, nil
}
func (n *noopMetadataClient) GetSeasonInformation(int, int) (content.SeriesDetails, error) {
	return content.SeriesDetails{}, nil
}
func (n *noopMetadataClient) GetEpisodeInformation(int, int, int) (content.SeriesDetails, error) {
	return content.SeriesDetails{}, nil
}

type testEnv struct {
	e               *echo.Echo
	cfg             *config.Config
	authSvc         services.AuthService
	userSvc         services.UserService
	libSvc          services.LibraryService
	mediaSvc        services.MediaService
	imageSvc        services.ImageService
	scannerSvc      services.ScannerService
	activitySvc     services.ActivityService
	serverSvc       services.ServerService
	displayPrefRepo interface {
		Get(ctx context.Context, id string, userID int64, client string) (*domain.DisplayPreference, error)
	}
	admin       *domain.User
	regularUser *domain.User
	adminToken  string
	adminAppID  int64
	userToken   string
	movie       *domain.MediaItem
	series      *domain.MediaItem
	season      *domain.MediaItem
	ep1         *domain.MediaItem
	ep2         *domain.MediaItem
	movieLib    *domain.MediaLibrary
	seriesLib   *domain.MediaLibrary
}

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
}

func createSyntheticVideo(t *testing.T, path string, durationSec int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cmd := exec.Command("ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:r=24",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100",
		"-t", itoa(durationSec),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "ultrafast",
		"-c:a", "aac", "-b:a", "64k",
		path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg synthetic video failed: %v\n%s", err, string(out))
	}
}

func createTestPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func itoa(v int) string {
	return json.Number(strings.TrimSpace(string(rune('0'+v)))).String()
}

func setupTestEnv(t *testing.T) *testEnv {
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
		ServerName:       "Pequod Test",
		PublicURL:        "http://localhost:8080",
		JellyfinBasePath: "/jellyfin",
		FinishedWizard:   true,
		PersistentDir:    dataDir,
		CacheDir:         cacheDir,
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
	libRepo := sqlite.NewLibraryRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	stateRepo := sqlite.NewUserMediaStateRepository(db)
	colRepo := sqlite.NewCollectionRepository(db)
	plRepo := sqlite.NewPlaylistRepository(db)
	actRepo := sqlite.NewActivityRepository(db)
	dpRepo := sqlite.NewDisplayPreferenceRepository(db)

	activitySvc := services.NewActivityService(actRepo)
	serverSvc := services.NewServerService(cfg)
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, activitySvc, "test-secret-key-32-bytes-long-!!")
	userSvc := services.NewUserService(userRepo, inviteRepo, sessionRepo, activitySvc)
	imageSvc := services.NewImageService(artworkRepo, cacheDir)
	scannerSvc := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imageSvc, activitySvc, &noopMetadataClient{})
	libSvc := services.NewLibraryService(libRepo, itemRepo, streamRepo, artworkRepo, stateRepo, colRepo, plRepo, userRepo, scannerSvc, nil)
	mediaSvc := services.NewMediaService(itemRepo, streamRepo, userRepo, activitySvc, cfg)
	t.Cleanup(func() { mediaSvc.StopAllSessions() })

	ctx := context.Background()
	admin, err := authSvc.CreateUser(ctx, nil, "admin", "PrimaryAdmin123!", domain.RoleAdmin, true)
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	regularUser, err := userSvc.CreateUser(ctx, services.CreateUserParams{
		Username: "alice",
		Password: "PrimaryAlice123!",
		Role:     domain.RoleUser,
	})
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}

	adminAP, err := authSvc.CreateAppPassword(ctx, admin.ID, "Admin TV", "AdminAppPass123!")
	if err != nil {
		t.Fatalf("CreateAppPassword admin: %v", err)
	}
	userAP, err := authSvc.CreateAppPassword(ctx, regularUser.ID, "Alice Phone", "AliceAppPass123!")
	if err != nil {
		t.Fatalf("CreateAppPassword alice: %v", err)
	}

	// Create synthetic media files
	movieFolder := filepath.Join(moviesDir, "The Pequod Voyage (2024)")
	movieVideo := filepath.Join(movieFolder, "The Pequod Voyage (2024).mp4")
	createSyntheticVideo(t, movieVideo, 4)
	createTestPNG(t, filepath.Join(movieFolder, "poster.png"), 300, 450)
	if err := os.WriteFile(filepath.Join(movieFolder, "The Pequod Voyage (2024).en.srt"), []byte("1\n00:00:00,500 --> 00:00:02,500\nCall me Ishmael.\n"), 0644); err != nil {
		t.Fatalf("write srt: %v", err)
	}

	showFolder := filepath.Join(seriesDir, "Ocean Tales")
	ep1Path := filepath.Join(showFolder, "Season 1", "Ocean Tales S01E01.mp4")
	ep2Path := filepath.Join(showFolder, "Season 1", "Ocean Tales S01E02.mp4")
	createSyntheticVideo(t, ep1Path, 3)
	createSyntheticVideo(t, ep2Path, 3)
	createTestPNG(t, filepath.Join(showFolder, "poster.png"), 200, 300)

	// Create libraries directly via libRepo or AddLibrary without async race, then ScanLibrary synchronously.
	movieLib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		UUID:        domain.NewUUID(),
		Name:        "Movies",
		DevicePath:  moviesDir,
		MediaType:   domain.LibraryTypeMovies,
		OwnerID:     admin.ID,
		ScanEnabled: true,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create movieLib: %v", err)
	}
	seriesLib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		UUID:        domain.NewUUID(),
		Name:        "TV Shows",
		DevicePath:  seriesDir,
		MediaType:   domain.LibraryTypeSeries,
		OwnerID:     admin.ID,
		ScanEnabled: true,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create seriesLib: %v", err)
	}

	if err := scannerSvc.ScanLibrary(ctx, movieLib); err != nil {
		t.Fatalf("ScanLibrary movies: %v", err)
	}
	if err := scannerSvc.ScanLibrary(ctx, seriesLib); err != nil {
		t.Fatalf("ScanLibrary series: %v", err)
	}

	movieItems, _, err := libSvc.QueryItems(ctx, admin, repository.ItemFilter{
		LibraryID:  &movieLib.ID,
		MediaTypes: []string{domain.MediaTypeMovie},
		Recursive:  true,
	})
	if err != nil || len(movieItems) != 1 {
		t.Fatalf("expected 1 movie, got %d (err=%v)", len(movieItems), err)
	}
	movie, err := libSvc.GetItem(ctx, admin, movieItems[0].ID)
	if err != nil {
		t.Fatalf("GetItem movie: %v", err)
	}

	seriesItems, _, err := libSvc.QueryItems(ctx, admin, repository.ItemFilter{
		LibraryID:  &seriesLib.ID,
		MediaTypes: []string{domain.MediaTypeSeries},
		Recursive:  true,
	})
	if err != nil || len(seriesItems) != 1 {
		t.Fatalf("expected 1 series, got %d (err=%v)", len(seriesItems), err)
	}
	series := &seriesItems[0]

	seasons, err := libSvc.GetSeasons(ctx, admin, series.ID)
	if err != nil || len(seasons) != 1 {
		t.Fatalf("expected 1 season, got %d (err=%v)", len(seasons), err)
	}
	episodes, err := libSvc.GetEpisodes(ctx, admin, series.ID, nil)
	if err != nil || len(episodes) != 2 {
		t.Fatalf("expected 2 episodes, got %d (err=%v)", len(episodes), err)
	}

	e := echo.New()
	jfGroup := e.Group(cfg.JellyfinBasePath)
	jellyfin.RegisterRoutes(jfGroup, jellyfin.HandlerDeps{
		Config:          cfg,
		AuthService:     authSvc,
		UserService:     userSvc,
		LibraryService:  libSvc,
		MediaService:    mediaSvc,
		ImageService:    imageSvc,
		ScannerService:  scannerSvc,
		ActivityService: activitySvc,
		ServerService:   serverSvc,
		DisplayPrefRepo: dpRepo,
	})

	_, _, adminTok, err := authSvc.AuthenticateJellyfin(ctx, "admin", adminAP.PlaintextPassword, "admin-dev-1", "LivingRoomTV", "Swiftfin", "1.0", "127.0.0.1")
	if err != nil {
		t.Fatalf("AuthenticateJellyfin admin: %v", err)
	}
	_, _, userTok, err := authSvc.AuthenticateJellyfin(ctx, "alice", userAP.PlaintextPassword, "alice-dev-1", "iPhone", "Jellyfin Mobile", "1.0", "127.0.0.1")
	if err != nil {
		t.Fatalf("AuthenticateJellyfin alice: %v", err)
	}

	return &testEnv{
		e:               e,
		cfg:             cfg,
		authSvc:         authSvc,
		userSvc:         userSvc,
		libSvc:          libSvc,
		mediaSvc:        mediaSvc,
		imageSvc:        imageSvc,
		scannerSvc:      scannerSvc,
		activitySvc:     activitySvc,
		serverSvc:       serverSvc,
		displayPrefRepo: dpRepo,
		admin:           admin,
		regularUser:     regularUser,
		adminToken:      adminTok,
		adminAppID:      adminAP.AppPassword.ID,
		userToken:       userTok,
		movie:           movie,
		series:          series,
		season:          &seasons[0],
		ep1:             &episodes[0],
		ep2:             &episodes[1],
		movieLib:        movieLib,
		seriesLib:       seriesLib,
	}
}

func doReq(t *testing.T, e *echo.Echo, method, target string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestParseMediaBrowserHeaderAndMiddleware(t *testing.T) {
	parsed := middleware.ParseMediaBrowserHeader(`MediaBrowser client="Jellyfin Web", Device="Chrome, Linux", DeviceId="dev-99", version=10.10.3, TOKEN="tok-abc"`)
	if parsed.Scheme != "MediaBrowser" {
		t.Fatalf("expected MediaBrowser scheme, got %q", parsed.Scheme)
	}
	if parsed.Client != "Jellyfin Web" || parsed.Device != "Chrome, Linux" || parsed.DeviceID != "dev-99" || parsed.Version != "10.10.3" || parsed.Token != "tok-abc" {
		t.Fatalf("unexpected parsed auth: %+v", parsed)
	}

	parsedEmby := middleware.ParseMediaBrowserHeader(`emby Device=Kodi, Client=Kodi, DeviceId=k1, Version=9.0, Token=xyz`)
	if parsedEmby.Scheme != "Emby" || parsedEmby.Device != "Kodi" || parsedEmby.Token != "xyz" {
		t.Fatalf("unexpected parsed emby auth: %+v", parsedEmby)
	}
}

func TestJellyfinPublicAndAuthFlows(t *testing.T) {
	env := setupTestEnv(t)

	// 1. Public endpoints
	rec := doReq(t, env.e, http.MethodGet, "/jellyfin/System/Info/Public", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PublicInfo status = %d: %s", rec.Code, rec.Body.String())
	}
	var pubInfo jellyfin.PublicSystemInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &pubInfo); err != nil {
		t.Fatalf("unmarshal PublicInfo: %v", err)
	}
	if pubInfo.Id != env.cfg.ServerID || pubInfo.ServerName != env.cfg.ServerName || !pubInfo.StartupWizardCompleted {
		t.Fatalf("unexpected PublicInfo: %+v", pubInfo)
	}

	for _, ep := range []struct{ m, p string }{
		{http.MethodGet, "/jellyfin/System/Ping"},
		{http.MethodPost, "/jellyfin/System/Ping"},
		{http.MethodGet, "/jellyfin/Branding/Configuration"},
		{http.MethodGet, "/jellyfin/Branding/Css"},
		{http.MethodGet, "/jellyfin/QuickConnect/Enabled"},
		{http.MethodGet, "/jellyfin/Localization/Options"},
		{http.MethodGet, "/jellyfin/Users/Public"},
	} {
		r := doReq(t, env.e, ep.m, ep.p, nil, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s %s status = %d", ep.m, ep.p, r.Code)
		}
	}

	// 2. Primary password MUST be rejected on /Users/AuthenticateByName
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Users/AuthenticateByName", map[string]string{
		"Username": "admin",
		"Pw":       "PrimaryAdmin123!",
	}, map[string]string{
		"Authorization": `MediaBrowser Client="Swiftfin", Device="AppleTV", DeviceId="tv1", Version="1.0"`,
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using primary password, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. App Password MUST succeed and return User, SessionInfo, AccessToken, ServerId
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Users/AuthenticateByName", map[string]string{
		"Username": "admin",
		"Pw":       "AdminAppPass123!",
	}, map[string]string{
		"X-Emby-Authorization": `MediaBrowser Client="Swiftfin", Device="AppleTV", DeviceId="tv1", Version="1.2"`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for app password auth, got %d: %s", rec.Code, rec.Body.String())
	}
	var authRes jellyfin.AuthenticationResult
	if err := json.Unmarshal(rec.Body.Bytes(), &authRes); err != nil {
		t.Fatalf("unmarshal AuthResult: %v", err)
	}
	if authRes.AccessToken == "" || authRes.ServerId != env.cfg.ServerID || authRes.User.Id != env.admin.UUID {
		t.Fatalf("unexpected AuthResult: %+v", authRes)
	}
	if authRes.SessionInfo.Client != "Swiftfin" || authRes.SessionInfo.DeviceName != "AppleTV" || authRes.SessionInfo.DeviceId != "tv1" {
		t.Fatalf("unexpected SessionInfo: %+v", authRes.SessionInfo)
	}

	// 4. Token extraction variants: X-Emby-Token, X-MediaBrowser-Token, ?api_key=, ?ApiKey=, Authorization
	for _, tc := range []struct {
		url     string
		headers map[string]string
	}{
		{"/jellyfin/Users/Me", map[string]string{"Authorization": `MediaBrowser Client="Test", Token="` + authRes.AccessToken + `"`}},
		{"/jellyfin/Users/Me", map[string]string{"X-Emby-Token": authRes.AccessToken}},
		{"/jellyfin/Users/Me", map[string]string{"X-MediaBrowser-Token": authRes.AccessToken}},
		{"/jellyfin/Users/Me?api_key=" + authRes.AccessToken, nil},
		{"/jellyfin/Users/Me?ApiKey=" + authRes.AccessToken, nil},
	} {
		r := doReq(t, env.e, http.MethodGet, tc.url, nil, tc.headers)
		if r.Code != http.StatusOK {
			t.Fatalf("token auth failed for %s (%v): %d %s", tc.url, tc.headers, r.Code, r.Body.String())
		}
	}

	// Dashed UUID normalization on /Users/:userId
	dashedAdminUUID := domain.FormatDashedUUID(env.admin.UUID)
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Users/"+dashedAdminUUID, nil, map[string]string{"X-Emby-Token": authRes.AccessToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /Users/:dashedUUID status = %d: %s", rec.Code, rec.Body.String())
	}

	// Admin-only routes reject regular user with 403
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Library/Refresh", nil, map[string]string{"X-Emby-Token": env.userToken})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin Library/Refresh, got %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Environment/DirectoryContents?path="+env.cfg.PersistentDir, nil, map[string]string{"X-Emby-Token": env.adminToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin DirectoryContents, got %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Revoking App Password MUST immediately invalidate all tokens issued under it
	if err := env.authSvc.RevokeAppPassword(context.Background(), env.admin.ID, env.adminAppID); err != nil {
		t.Fatalf("RevokeAppPassword: %v", err)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Users/Me", nil, map[string]string{"X-Emby-Token": authRes.AccessToken})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after app password revocation, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestJellyfinItemsHierarchyImagesAndSearch(t *testing.T) {
	env := setupTestEnv(t)
	h := map[string]string{"X-Emby-Token": env.adminToken}

	// Views
	rec := doReq(t, env.e, http.MethodGet, "/jellyfin/Users/"+domain.FormatDashedUUID(env.admin.UUID)+"/Views", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Views status = %d: %s", rec.Code, rec.Body.String())
	}
	var views jellyfin.QueryResult[jellyfin.BaseItemDto]
	if err := json.Unmarshal(rec.Body.Bytes(), &views); err != nil {
		t.Fatalf("unmarshal Views: %v", err)
	}
	if views.TotalRecordCount != 2 || views.Items[0].Type != "CollectionFolder" {
		t.Fatalf("unexpected views: %+v", views)
	}

	// VirtualFolders
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Library/VirtualFolders", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("VirtualFolders status = %d", rec.Code)
	}

	// Items filtered by ParentId (movie library) & IncludeItemTypes
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Users/"+env.admin.UUID+"/Items?ParentId="+env.movieLib.UUID+"&IncludeItemTypes=Movie&Recursive=true", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Items status = %d: %s", rec.Code, rec.Body.String())
	}
	var moviesRes jellyfin.QueryResult[jellyfin.BaseItemDto]
	if err := json.Unmarshal(rec.Body.Bytes(), &moviesRes); err != nil {
		t.Fatalf("unmarshal Items: %v", err)
	}
	if moviesRes.TotalRecordCount != 1 || moviesRes.Items[0].Id != env.movie.UUID || moviesRes.Items[0].Type != "Movie" {
		t.Fatalf("unexpected movie items: %+v", moviesRes)
	}

	// Series -> Seasons -> Episodes
	dashedSeriesUUID := domain.FormatDashedUUID(env.series.UUID)
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Shows/"+dashedSeriesUUID+"/Seasons", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Seasons status = %d: %s", rec.Code, rec.Body.String())
	}
	var seasonsRes jellyfin.QueryResult[jellyfin.BaseItemDto]
	if err := json.Unmarshal(rec.Body.Bytes(), &seasonsRes); err != nil {
		t.Fatalf("unmarshal Seasons: %v", err)
	}
	if seasonsRes.TotalRecordCount != 1 || seasonsRes.Items[0].Type != "Season" {
		t.Fatalf("unexpected seasons: %+v", seasonsRes)
	}

	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Shows/"+dashedSeriesUUID+"/Episodes?Season=1", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Episodes status = %d: %s", rec.Code, rec.Body.String())
	}
	var epsRes jellyfin.QueryResult[jellyfin.BaseItemDto]
	if err := json.Unmarshal(rec.Body.Bytes(), &epsRes); err != nil {
		t.Fatalf("unmarshal Episodes: %v", err)
	}
	if epsRes.TotalRecordCount != 2 || epsRes.Items[0].Type != "Episode" || epsRes.Items[0].SeriesId != env.series.UUID {
		t.Fatalf("unexpected episodes: %+v", epsRes)
	}

	// Latest & Search/Hints & Filters2
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Items/Latest?Limit=5", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Latest status = %d: %s", rec.Code, rec.Body.String())
	}
	var latest []jellyfin.BaseItemDto
	if err := json.Unmarshal(rec.Body.Bytes(), &latest); err != nil || len(latest) < 2 {
		t.Fatalf("unexpected latest: %v %s", err, rec.Body.String())
	}

	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Search/Hints?SearchTerm=Pequod", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Search/Hints status = %d: %s", rec.Code, rec.Body.String())
	}
	var hints jellyfin.SearchHintResult
	if err := json.Unmarshal(rec.Body.Bytes(), &hints); err != nil || hints.TotalRecordCount < 1 {
		t.Fatalf("unexpected search hints: %v %s", err, rec.Body.String())
	}

	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Items/Filters2", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Filters2 status = %d", rec.Code)
	}

	// Images resize + ETag + HEAD
	imgURL := "/jellyfin/Items/" + env.movie.UUID + "/Images/Primary?maxWidth=100&quality=80"
	rec = doReq(t, env.e, http.MethodGet, imgURL, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Image GET status = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("expected image/jpeg, got %q", ct)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header")
	}
	imgCfg, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || imgCfg.Width > 100 {
		t.Fatalf("expected resized image width <= 100, got %+v (err=%v)", imgCfg, err)
	}

	rec = doReq(t, env.e, http.MethodHead, imgURL, nil, nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("Image HEAD failed: code=%d len=%d", rec.Code, rec.Body.Len())
	}
	rec = doReq(t, env.e, http.MethodGet, imgURL, nil, map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 on matching ETag, got %d", rec.Code)
	}
}

func TestJellyfinPlaybackDirectHLSAndSubtitles(t *testing.T) {
	env := setupTestEnv(t)
	h := map[string]string{"X-Emby-Token": env.adminToken}
	movieUUID := env.movie.UUID

	// 1. PlaybackInfo
	rec := doReq(t, env.e, http.MethodPost, "/jellyfin/Items/"+movieUUID+"/PlaybackInfo", map[string]any{}, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("PlaybackInfo status = %d: %s", rec.Code, rec.Body.String())
	}
	var pb jellyfin.PlaybackInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pb); err != nil {
		t.Fatalf("unmarshal PlaybackInfo: %v", err)
	}
	if len(pb.MediaSources) != 1 {
		t.Fatalf("expected 1 MediaSource, got %d", len(pb.MediaSources))
	}
	ms := pb.MediaSources[0]
	if !strings.Contains(ms.DirectStreamUrl, "/Videos/"+movieUUID+"/stream.mp4") {
		t.Fatalf("unexpected DirectStreamUrl: %q", ms.DirectStreamUrl)
	}
	if !strings.Contains(ms.TranscodingUrl, "/Videos/"+movieUUID+"/master.m3u8") {
		t.Fatalf("unexpected TranscodingUrl: %q", ms.TranscodingUrl)
	}

	// Find subtitle stream DeliveryUrl
	var subDeliveryURL string
	for _, st := range ms.MediaStreams {
		if st.Type == "Subtitle" {
			subDeliveryURL = st.DeliveryUrl
			break
		}
	}
	if subDeliveryURL == "" {
		t.Fatalf("expected subtitle DeliveryUrl in MediaStreams: %+v", ms.MediaStreams)
	}

	// 2. WebVTT subtitle delivery
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin"+subDeliveryURL, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Subtitle GET status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Body.String(), "Call me Ishmael.") {
		t.Fatalf("unexpected subtitle body: %q", rec.Body.String())
	}

	// 3. Direct Play + Range + Download
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin"+ms.DirectStreamUrl, nil, map[string]string{"Range": "bytes=0-63"})
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 64 {
		t.Fatalf("Direct Play Range status=%d len=%d", rec.Code, rec.Body.Len())
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Items/"+movieUUID+"/Download", nil, h)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("Download status=%d disp=%q", rec.Code, rec.Header().Get("Content-Disposition"))
	}

	// 4. HEAD /Videos/:itemId/master.m3u8 MUST NOT fall through to :streamTarget
	rec = doReq(t, env.e, http.MethodHead, "/jellyfin"+ms.TranscodingUrl, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "mpegurl") {
		t.Fatalf("HEAD master.m3u8 failed: status=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// 5. GET /Videos/:itemId/master.m3u8 + segment 0.ts
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin"+ms.TranscodingUrl, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET master.m3u8 status=%d: %s", rec.Code, rec.Body.String())
	}
	playlist := rec.Body.String()
	if !strings.Contains(playlist, "#EXTM3U") || !strings.Contains(playlist, "/jellyfin/Videos/"+movieUUID+"/hls1/") {
		t.Fatalf("unexpected m3u8 playlist:\n%s", playlist)
	}

	// Extract first segment URL from playlist
	var segURL string
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "/jellyfin/Videos/") && strings.Contains(line, ".ts") {
			segURL = line
			break
		}
	}
	if segURL == "" || !strings.Contains(segURL, "api_key=") {
		t.Fatalf("expected segment URL with forwarded api_key in playlist:\n%s", playlist)
	}

	rec = doReq(t, env.e, http.MethodGet, segURL, nil, nil)
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("HLS segment GET failed: status=%d len=%d", rec.Code, rec.Body.Len())
	}

	// 6. Stop active encodings (HEAD + GET with same PlaySessionId must share 1 session)
	sessions := env.mediaSvc.GetAllSessions()
	if len(sessions) != 1 {
		t.Fatalf("expected exactly 1 active transcode session, got %d", len(sessions))
	}
	rec = doReq(t, env.e, http.MethodDelete, "/jellyfin/Videos/ActiveEncodings?PlaySessionId="+pb.PlaySessionId, nil, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE ActiveEncodings status = %d", rec.Code)
	}
	if remaining := env.mediaSvc.GetAllSessions(); len(remaining) != 0 {
		t.Fatalf("expected 0 sessions after stop, got %d", len(remaining))
	}

	// 7. EnableTranscoding=false enforcement (body and query)
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Items/"+movieUUID+"/PlaybackInfo", map[string]any{
		"EnableDirectPlay":   false,
		"EnableDirectStream": false,
		"EnableTranscoding":  false,
	}, h)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when EnableDirectPlay=false & EnableTranscoding=false, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Items/"+movieUUID+"/PlaybackInfo?EnableDirectPlay=false&EnableDirectStream=false&EnableTranscoding=false", map[string]any{}, h)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when query EnableTranscoding=false, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Items/"+movieUUID+"/PlaybackInfo", map[string]any{
		"EnableTranscoding": false,
	}, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when DirectPlay allowed & EnableTranscoding=false, got %d", rec.Code)
	}
	var noTxPB jellyfin.PlaybackInfoResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &noTxPB)
	if noTxPB.MediaSources[0].SupportsTranscoding || noTxPB.MediaSources[0].TranscodingUrl != "" {
		t.Fatalf("expected SupportsTranscoding=false & empty TranscodingUrl, got %+v", noTxPB.MediaSources[0])
	}

	// 8. Cross-user & cross-item HLS session isolation + ReportPlaybackStopped cleanup
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Videos/"+movieUUID+"/master.m3u8?PlaySessionId=aliased-ps-1", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin master.m3u8 failed: %d", rec.Code)
	}
	sessions = env.mediaSvc.GetAllSessions()
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	adminSessID := sessions[0].SessionID
	userH := map[string]string{"X-Emby-Token": env.userToken}

	// User B cannot hijack admin's session via master.m3u8, hls1 segment, or ActiveEncodings
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Videos/"+movieUUID+"/master.m3u8?PlaySessionId="+adminSessID, nil, userH)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user master.m3u8, got %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Videos/"+movieUUID+"/hls1/"+adminSessID+"/0.ts", nil, userH)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user hls1 segment, got %d", rec.Code)
	}
	// Cross-item segment access must also fail even for the same user
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Videos/"+env.ep1.UUID+"/hls1/"+adminSessID+"/0.ts", nil, h)
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("expected 403/404 for cross-item hls1 segment, got %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodDelete, "/jellyfin/Videos/ActiveEncodings?PlaySessionId="+adminSessID, nil, userH)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-user DELETE ActiveEncodings, got %d", rec.Code)
	}
	if len(env.mediaSvc.GetAllSessions()) != 1 {
		t.Fatal("admin session should still be active after unauthorized delete")
	}

	// ReportPlaybackStopped with aliased PlaySessionId stops the on-demand transcode session
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Sessions/Playing/Stopped", map[string]any{
		"ItemId":        movieUUID,
		"PlaySessionId": "aliased-ps-1",
		"PositionTicks": int64(1000),
	}, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Stopped status = %d", rec.Code)
	}
	if remaining := env.mediaSvc.GetAllSessions(); len(remaining) != 0 {
		t.Fatalf("expected 0 sessions after ReportPlaybackStopped with aliased PlaySessionId, got %d", len(remaining))
	}
}

func TestJellyfinUserDataDisplayPrefsCollectionsAndWebSocket(t *testing.T) {
	env := setupTestEnv(t)
	h := map[string]string{"X-Emby-Token": env.adminToken}
	userUUID := env.admin.UUID

	// 1. Playback reporting -> Progress -> Resume -> Stopped
	rec := doReq(t, env.e, http.MethodPost, "/jellyfin/Sessions/Playing", map[string]any{
		"ItemId":        env.movie.UUID,
		"PlaySessionId": "ps-1",
		"PlayMethod":    "DirectPlay",
	}, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Playing start status = %d", rec.Code)
	}

	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Sessions/Playing/Progress", map[string]any{
		"ItemId":        env.movie.UUID,
		"PlaySessionId": "ps-1",
		"PositionTicks": int64(15_000_000),
	}, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Playing progress status = %d", rec.Code)
	}

	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/UserItems/"+env.movie.UUID+"/UserData", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetUserData status = %d", rec.Code)
	}
	var ud jellyfin.UserItemDataDto
	_ = json.Unmarshal(rec.Body.Bytes(), &ud)
	if ud.PlaybackPositionTicks != 15_000_000 {
		t.Fatalf("expected 15000000 ticks, got %d", ud.PlaybackPositionTicks)
	}

	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Users/"+userUUID+"/Items/Resume", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Resume status = %d", rec.Code)
	}
	var resume jellyfin.QueryResult[jellyfin.BaseItemDto]
	_ = json.Unmarshal(rec.Body.Bytes(), &resume)
	if resume.TotalRecordCount != 1 || resume.Items[0].Id != env.movie.UUID {
		t.Fatalf("unexpected resume items: %+v", resume)
	}

	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Sessions/Playing/Stopped", map[string]any{
		"ItemId":        env.movie.UUID,
		"PlaySessionId": "ps-1",
		"PositionTicks": int64(16_000_000),
	}, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Playing stopped status = %d", rec.Code)
	}

	// 2. Played & NextUp & Favorite
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Users/"+userUUID+"/PlayedItems/"+env.ep1.UUID, nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("MarkPlayed ep1 status = %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Shows/NextUp?SeriesId="+env.series.UUID, nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("NextUp status = %d", rec.Code)
	}
	var nextUp jellyfin.QueryResult[jellyfin.BaseItemDto]
	_ = json.Unmarshal(rec.Body.Bytes(), &nextUp)
	if nextUp.TotalRecordCount != 1 || nextUp.Items[0].Id != env.ep2.UUID {
		t.Fatalf("expected ep2 as NextUp, got %+v", nextUp)
	}

	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Users/"+userUUID+"/FavoriteItems/"+env.movie.UUID, nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("Favorite status = %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Items?Filters=IsFavorite&Recursive=true", nil, h)
	var favs jellyfin.QueryResult[jellyfin.BaseItemDto]
	_ = json.Unmarshal(rec.Body.Bytes(), &favs)
	if favs.TotalRecordCount != 1 || favs.Items[0].Id != env.movie.UUID {
		t.Fatalf("expected movie in favorites, got %+v", favs)
	}

	// 3. DisplayPreferences
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/DisplayPreferences/usersettings?client=emby", jellyfin.DisplayPreferencesDto{
		SortBy:      "DateCreated",
		SortOrder:   "Descending",
		CustomPrefs: map[string]string{"theme": "dark"},
	}, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("UpdateDisplayPreferences status = %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/DisplayPreferences/usersettings?client=emby", nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetDisplayPreferences status = %d", rec.Code)
	}
	var dp jellyfin.DisplayPreferencesDto
	_ = json.Unmarshal(rec.Body.Bytes(), &dp)
	if dp.SortBy != "DateCreated" || dp.CustomPrefs["theme"] != "dark" {
		t.Fatalf("unexpected DisplayPreferences: %+v", dp)
	}

	// 4. Collections & Playlists
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Collections?Name=SeaStories&Ids="+env.movie.UUID, nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("CreateCollection status = %d: %s", rec.Code, rec.Body.String())
	}
	var colRes jellyfin.CollectionCreationResult
	_ = json.Unmarshal(rec.Body.Bytes(), &colRes)
	if colRes.Id == "" {
		t.Fatal("expected collection Id")
	}
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Collections/"+colRes.Id+"/Items?Ids="+env.ep1.UUID, nil, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("AddCollectionItems status = %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Items?ParentId="+colRes.Id, nil, h)
	var colItems jellyfin.QueryResult[jellyfin.BaseItemDto]
	_ = json.Unmarshal(rec.Body.Bytes(), &colItems)
	if colItems.TotalRecordCount != 2 {
		t.Fatalf("expected 2 collection items, got %d", colItems.TotalRecordCount)
	}
	rec = doReq(t, env.e, http.MethodDelete, "/jellyfin/Collections/"+colRes.Id+"/Items?Ids="+env.ep1.UUID, nil, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("RemoveCollectionItems status = %d", rec.Code)
	}
	// Non-admin/non-owner cannot mutate admin's collection
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Collections/"+colRes.Id+"/Items?Ids="+env.ep1.UUID, nil, map[string]string{"X-Emby-Token": env.userToken})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner mutates collection, got %d", rec.Code)
	}

	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Playlists?Name=WatchLater&Ids="+env.movie.UUID, nil, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("CreatePlaylist status = %d: %s", rec.Code, rec.Body.String())
	}
	var plRes jellyfin.PlaylistCreationResult
	_ = json.Unmarshal(rec.Body.Bytes(), &plRes)
	rec = doReq(t, env.e, http.MethodPost, "/jellyfin/Playlists/"+plRes.Id+"/Items?Ids="+env.ep2.UUID, nil, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("AddPlaylistItems status = %d", rec.Code)
	}
	rec = doReq(t, env.e, http.MethodGet, "/jellyfin/Playlists/"+plRes.Id+"/Items", nil, h)
	var plItems jellyfin.QueryResult[jellyfin.BaseItemDto]
	_ = json.Unmarshal(rec.Body.Bytes(), &plItems)
	if plItems.TotalRecordCount != 2 {
		t.Fatalf("expected 2 playlist items, got %d", plItems.TotalRecordCount)
	}
	rec = doReq(t, env.e, http.MethodDelete, "/jellyfin/Playlists/"+plRes.Id+"/Items?EntryIds="+env.ep2.UUID, nil, h)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("RemovePlaylistItems status = %d", rec.Code)
	}

	// 5. WebSocket /jellyfin/socket KeepAlive
	srv := httptest.NewServer(env.e)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/jellyfin/socket?api_key=" + env.adminToken
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WebSocket dial failed: %v", err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var initMsg map[string]any
	if err := conn.ReadJSON(&initMsg); err != nil {
		t.Fatalf("read initial ForceKeepAlive: %v", err)
	}
	if initMsg["MessageType"] != "ForceKeepAlive" {
		t.Fatalf("expected ForceKeepAlive, got %+v", initMsg)
	}

	if err := conn.WriteJSON(map[string]any{"MessageType": "KeepAlive"}); err != nil {
		t.Fatalf("write KeepAlive: %v", err)
	}
	var kaMsg map[string]any
	if err := conn.ReadJSON(&kaMsg); err != nil {
		t.Fatalf("read KeepAlive reply: %v", err)
	}
	if kaMsg["MessageType"] != "KeepAlive" {
		t.Fatalf("expected KeepAlive reply, got %+v", kaMsg)
	}

	// 6. WebSocket closes cleanly with PolicyViolation when user token is revoked
	if err := env.authSvc.RevokeAppPassword(context.Background(), env.admin.ID, env.adminAppID); err != nil {
		t.Fatalf("RevokeAppPassword: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	for {
		var msg map[string]any
		readErr := conn.ReadJSON(&msg)
		if readErr != nil {
			if nerr, ok := readErr.(interface{ Timeout() bool }); ok && nerr.Timeout() {
				t.Fatalf("WebSocket remained open past deadline after token revocation: %v", readErr)
			}
			break
		}
	}

	// Also verify user disable disconnects an active WebSocket immediately on KeepAlive
	srv2 := httptest.NewServer(env.e)
	defer srv2.Close()
	wsURL2 := "ws" + strings.TrimPrefix(srv2.URL, "http") + "/jellyfin/socket?api_key=" + env.userToken
	conn2, resp2, err := websocket.DefaultDialer.Dial(wsURL2, nil)
	if err != nil {
		t.Fatalf("WebSocket 2 dial failed: %v", err)
	}
	if resp2 != nil && resp2.Body != nil {
		_ = resp2.Body.Close()
	}
	defer conn2.Close()
	_ = conn2.SetReadDeadline(time.Now().Add(3 * time.Second))
	var init2 map[string]any
	if err := conn2.ReadJSON(&init2); err != nil {
		t.Fatalf("read initial ForceKeepAlive 2: %v", err)
	}
	disabled := true
	if _, err := env.userSvc.UpdateUser(context.Background(), env.regularUser.ID, services.UpdateUserParams{IsDisabled: &disabled}); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	_ = conn2.WriteJSON(map[string]any{"MessageType": "KeepAlive"})
	_ = conn2.SetReadDeadline(time.Now().Add(4 * time.Second))
	for {
		var msg map[string]any
		if readErr := conn2.ReadJSON(&msg); readErr != nil {
			if nerr, ok := readErr.(interface{ Timeout() bool }); ok && nerr.Timeout() {
				t.Fatalf("WebSocket remained open past deadline after user disable: %v", readErr)
			}
			break
		}
	}
}
