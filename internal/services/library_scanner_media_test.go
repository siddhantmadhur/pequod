package services_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/services"
	"github.com/siddhantmadhur/pequod/pkg/content"
)

// --- Worker E Mocks (prefixed with mockE to avoid collisions) ---

type mockEActivityService struct {
	mu       sync.Mutex
	logs     []domain.ActivityLog
	started  []string
	stopped  []int64
	nextHist int64
}

func (m *mockEActivityService) Log(_ context.Context, userID *int64, eventType string, itemID *int64, message, severity, metadata string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, domain.ActivityLog{
		UserID:    userID,
		EventType: eventType,
		ItemID:    itemID,
		Message:   message,
		Severity:  severity,
		Metadata:  metadata,
	})
}

func (m *mockEActivityService) ListLogs(_ context.Context, _, _ int) ([]domain.ActivityLog, int64, error) {
	return nil, 0, nil
}

func (m *mockEActivityService) StartPlayback(_ context.Context, _, _ int64, _, _, playMethod string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextHist++
	m.started = append(m.started, playMethod)
	return m.nextHist, nil
}

func (m *mockEActivityService) StopPlayback(_ context.Context, historyID int64, _ int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = append(m.stopped, historyID)
	return nil
}

func (m *mockEActivityService) GetUserHistory(_ context.Context, _ int64, _, _ int) ([]domain.PlaybackHistory, int64, error) {
	return nil, 0, nil
}

func (m *mockEActivityService) GetStats(_ context.Context, _ int) (*domain.PlaybackStats, error) {
	return &domain.PlaybackStats{}, nil
}

type mockEMetadataClient struct {
	enabled  bool
	movies   map[string]content.Movie
	shows    map[string]content.Show
	seasons  map[int]content.SeriesDetails
	episodes map[string]content.SeriesDetails
}

func (m *mockEMetadataClient) IsEnabled() bool { return m.enabled }
func (m *mockEMetadataClient) Authenticate() bool {
	return m.enabled
}
func (m *mockEMetadataClient) Fetch(_ content.FetchParams, _ any) error { return nil }

func (m *mockEMetadataClient) SearchMovies(p content.SearchParam) (content.MovieSearchResponse, error) {
	if !m.enabled {
		return content.MovieSearchResponse{}, nil
	}
	if mov, ok := m.movies[strings.ToLower(p.Query)]; ok {
		return content.MovieSearchResponse{Page: 1, Results: []content.Movie{mov}}, nil
	}
	return content.MovieSearchResponse{}, nil
}

func (m *mockEMetadataClient) SearchShows(p content.SearchParam) (content.ShowSearchResponse, error) {
	if !m.enabled {
		return content.ShowSearchResponse{}, nil
	}
	if sh, ok := m.shows[strings.ToLower(p.Query)]; ok {
		return content.ShowSearchResponse{Page: 1, Results: []content.Show{sh}}, nil
	}
	return content.ShowSearchResponse{}, nil
}

func (m *mockEMetadataClient) GetMovieDetails(id int) (content.Movie, error) {
	for _, mov := range m.movies {
		if mov.Id == id {
			return mov, nil
		}
	}
	return content.Movie{}, nil
}

func (m *mockEMetadataClient) GetShowDetails(id int) (content.Show, error) {
	for _, sh := range m.shows {
		if sh.Id == id {
			return sh, nil
		}
	}
	return content.Show{}, nil
}

func (m *mockEMetadataClient) GetSeasonInformation(_ int, seasonNo int) (content.SeriesDetails, error) {
	if s, ok := m.seasons[seasonNo]; ok {
		return s, nil
	}
	return content.SeriesDetails{}, nil
}

func (m *mockEMetadataClient) GetEpisodeInformation(_ int, seasonNo int, episodeNo int) (content.SeriesDetails, error) {
	key := formatSeasonEpKey(seasonNo, episodeNo)
	if ep, ok := m.episodes[key]; ok {
		return ep, nil
	}
	return content.SeriesDetails{}, nil
}

type mockEWatcherService struct {
	mu      sync.Mutex
	added   []int64
	removed []int64
}

func (m *mockEWatcherService) Start(_ context.Context) error { return nil }
func (m *mockEWatcherService) Stop() error                   { return nil }
func (m *mockEWatcherService) AddLibrary(lib *domain.MediaLibrary) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added = append(m.added, lib.ID)
	return nil
}
func (m *mockEWatcherService) RemoveLibrary(libraryID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removed = append(m.removed, libraryID)
	return nil
}

type mockEScannerService struct {
	mu      sync.Mutex
	scanned []int64
	scanCh  chan int64
}

func (m *mockEScannerService) ScanLibrary(_ context.Context, lib *domain.MediaLibrary) error {
	m.mu.Lock()
	m.scanned = append(m.scanned, lib.ID)
	m.mu.Unlock()
	if m.scanCh != nil {
		select {
		case m.scanCh <- lib.ID:
		default:
		}
	}
	return nil
}

func (m *mockEScannerService) ScanPath(_ context.Context, _ *domain.MediaLibrary, _ string) error {
	return nil
}

type mockELibraryRepo struct {
	mu   sync.RWMutex
	libs []domain.MediaLibrary
}

func (m *mockELibraryRepo) Create(_ context.Context, lib *domain.MediaLibrary) (*domain.MediaLibrary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.libs = append(m.libs, *lib)
	return lib, nil
}
func (m *mockELibraryRepo) Update(_ context.Context, _ *domain.MediaLibrary) error { return nil }
func (m *mockELibraryRepo) UpdateLastScanned(_ context.Context, _ int64, _ time.Time) error {
	return nil
}
func (m *mockELibraryRepo) Delete(_ context.Context, _ int64) error { return nil }
func (m *mockELibraryRepo) GetAll(_ context.Context) ([]domain.MediaLibrary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.MediaLibrary, len(m.libs))
	copy(out, m.libs)
	return out, nil
}
func (m *mockELibraryRepo) GetByID(_ context.Context, id int64) (*domain.MediaLibrary, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := range m.libs {
		if m.libs[i].ID == id {
			c := m.libs[i]
			return &c, nil
		}
	}
	return nil, domain.ErrNotFound
}
func (m *mockELibraryRepo) GetByUUID(_ context.Context, _ string) (*domain.MediaLibrary, error) {
	return nil, domain.ErrNotFound
}
func (m *mockELibraryRepo) GetAccessibleByUser(_ context.Context, _ int64, _ bool) ([]domain.MediaLibrary, error) {
	return nil, nil
}

type mockEMediaItemRepo struct {
	mu    sync.RWMutex
	items map[int64]*domain.MediaItem
}

func (m *mockEMediaItemRepo) Upsert(_ context.Context, item *domain.MediaItem) (*domain.MediaItem, error) {
	return item, nil
}
func (m *mockEMediaItemRepo) Update(_ context.Context, _ *domain.MediaItem) error { return nil }
func (m *mockEMediaItemRepo) Delete(_ context.Context, _ int64) error             { return nil }
func (m *mockEMediaItemRepo) DeleteByFilePathNotIn(_ context.Context, _ int64, _ []string) (int64, error) {
	return 0, nil
}
func (m *mockEMediaItemRepo) DeleteEmptyContainers(_ context.Context, _ int64) (int64, error) {
	return 0, nil
}
func (m *mockEMediaItemRepo) GetByID(_ context.Context, id int64) (*domain.MediaItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if item, ok := m.items[id]; ok {
		c := *item
		return &c, nil
	}
	return nil, domain.ErrNotFound
}
func (m *mockEMediaItemRepo) GetByUUID(_ context.Context, _ string) (*domain.MediaItem, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEMediaItemRepo) GetByFilePath(_ context.Context, _ string) (*domain.MediaItem, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEMediaItemRepo) GetByLibraryID(_ context.Context, _ int64) ([]domain.MediaItem, error) {
	return nil, nil
}
func (m *mockEMediaItemRepo) GetByParentID(_ context.Context, _ int64) ([]domain.MediaItem, error) {
	return nil, nil
}
func (m *mockEMediaItemRepo) GetBySeriesID(_ context.Context, _ int64) ([]domain.MediaItem, error) {
	return nil, nil
}
func (m *mockEMediaItemRepo) FindSeason(_ context.Context, _ int64, _ int) (*domain.MediaItem, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEMediaItemRepo) FindSeriesByPath(_ context.Context, _ int64, _ string) (*domain.MediaItem, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEMediaItemRepo) QueryItems(_ context.Context, _ repository.ItemFilter) ([]domain.MediaItem, int64, error) {
	return nil, 0, nil
}
func (m *mockEMediaItemRepo) GetNextUp(_ context.Context, _ int64, _ []int64, _ bool, _ *int64, _ int) ([]domain.MediaItem, error) {
	return nil, nil
}
func (m *mockEMediaItemRepo) GetGenres(_ context.Context, _ []int64, _ bool, _ *int64) ([]string, error) {
	return nil, nil
}

type mockEMediaStreamRepo struct {
	mu      sync.RWMutex
	streams map[int64][]domain.MediaStream
}

func (m *mockEMediaStreamRepo) ReplaceForItem(_ context.Context, itemID int64, streams []domain.MediaStream) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.streams[itemID] = streams
	return nil
}
func (m *mockEMediaStreamRepo) GetByItemID(_ context.Context, itemID int64) ([]domain.MediaStream, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.streams[itemID], nil
}
func (m *mockEMediaStreamRepo) GetByItemAndIndex(_ context.Context, itemID int64, idx int) (*domain.MediaStream, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, st := range m.streams[itemID] {
		if st.StreamIndex == idx {
			c := st
			return &c, nil
		}
	}
	return nil, domain.ErrNotFound
}

type mockEUserRepo struct {
	access map[int64][]int64
}

func (m *mockEUserRepo) Create(_ context.Context, u *domain.User) (*domain.User, error) {
	return u, nil
}
func (m *mockEUserRepo) Update(_ context.Context, _ *domain.User) error          { return nil }
func (m *mockEUserRepo) UpdatePassword(_ context.Context, _ int64, _ []byte) error { return nil }
func (m *mockEUserRepo) UpdateLastLogin(_ context.Context, _ int64, _ time.Time) error {
	return nil
}
func (m *mockEUserRepo) Delete(_ context.Context, _ int64) error { return nil }
func (m *mockEUserRepo) GetByID(_ context.Context, _ int64) (*domain.User, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEUserRepo) GetByUUID(_ context.Context, _ string) (*domain.User, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEUserRepo) GetByUsername(_ context.Context, _ string) (*domain.User, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEUserRepo) GetByEmail(_ context.Context, _ string) (*domain.User, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEUserRepo) GetAdmin(_ context.Context) (*domain.User, error) {
	return nil, domain.ErrNotFound
}
func (m *mockEUserRepo) GetAll(_ context.Context) ([]domain.User, error) { return nil, nil }
func (m *mockEUserRepo) Count(_ context.Context) (int64, error)          { return 0, nil }
func (m *mockEUserRepo) SetLibraryAccess(_ context.Context, userID int64, ids []int64) error {
	m.access[userID] = ids
	return nil
}
func (m *mockEUserRepo) GetLibraryAccess(_ context.Context, userID int64) ([]int64, error) {
	return m.access[userID], nil
}

// --- Test Helpers ---

func formatSeasonEpKey(s, e int) string {
	return strconv.Itoa(s) + ":" + strconv.Itoa(e)
}

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sqlite.InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func createTestUser(t *testing.T, db *sql.DB, username string, role int, perms domain.UserPermissions) *domain.User {
	t.Helper()
	userRepo := sqlite.NewUserRepository(db)
	u, err := userRepo.Create(context.Background(), &domain.User{
		UUID:        domain.NewUUID(),
		Username:    username,
		Role:        role,
		IsApproved:  true,
		Permissions: perms,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("Create user failed: %v", err)
	}
	return u
}

func makeSolidJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func makeSolidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 80, B: 60, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func createTestVideo(t *testing.T, path string, durationSec int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	cmd := exec.Command(
		"ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "testsrc=duration="+strconv.Itoa(durationSec)+":size=320x180:rate=15",
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+strconv.Itoa(durationSec),
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-shortest",
		path,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg createTestVideo failed: %v: %s", err, string(out))
	}
}

func createTestVideoWithEmbeddedSub(t *testing.T, path string, durationSec int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	srtPath := filepath.Join(t.TempDir(), "sub.srt")
	if err := os.WriteFile(srtPath, []byte("1\n00:00:00,000 --> 00:00:02,000\nHello Embedded\n\n"), 0644); err != nil {
		t.Fatalf("WriteFile srt failed: %v", err)
	}

	cmd := exec.Command(
		"ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "testsrc=duration="+strconv.Itoa(durationSec)+":size=320x180:rate=15",
		"-f", "lavfi", "-i", "sine=frequency=440:duration="+strconv.Itoa(durationSec),
		"-i", srtPath,
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-c:s", "srt",
		"-shortest",
		path,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg createTestVideoWithEmbeddedSub failed: %v: %s", err, string(out))
	}
}

// --- Tests ---

func TestImageService_CacheResizeAndTags(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)
	artworkRepo := sqlite.NewArtworkRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "imgadmin", domain.RoleAdmin, domain.DefaultUserPermissions())

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Movies", DevicePath: t.TempDir(), MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatalf("Create library failed: %v", err)
	}
	item, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib.ID, MediaType: domain.MediaTypeMovie, Title: "Poster Test", FilePath: "/tmp/poster-test.mkv",
	})
	if err != nil {
		t.Fatalf("Upsert item failed: %v", err)
	}

	jpegBytes := makeSolidJPEG(t, 400, 200)
	pngBytes := makeSolidPNG(t, 300, 150)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/poster.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jpegBytes)
		case "/logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	imgSvc := services.NewImageService(artworkRepo, cacheDir)

	// 1. Cache remote JPEG artwork
	art, err := imgSvc.CacheRemoteArtwork(ctx, item.ID, domain.ArtworkTypePrimary, srv.URL+"/poster.jpg")
	if err != nil {
		t.Fatalf("CacheRemoteArtwork failed: %v", err)
	}
	if art.Width != 400 || art.Height != 200 || art.Tag == "" {
		t.Fatalf("unexpected artwork dimensions/tag: %+v", art)
	}
	if _, err := os.Stat(art.LocalPath); err != nil {
		t.Fatalf("cached file missing: %v", err)
	}
	if got := imgSvc.GetPrimaryArtworkTag(ctx, item.ID); got != art.Tag {
		t.Fatalf("expected primary tag %q, got %q", art.Tag, got)
	}

	// 2. GetImage unresized
	raw, ct, etag, err := imgSvc.GetImage(ctx, item.ID, domain.ArtworkTypePrimary, 0, 0, 0)
	if err != nil {
		t.Fatalf("GetImage unresized failed: %v", err)
	}
	if ct != "image/jpeg" || etag != art.Tag || !bytes.Equal(jpegBytes, raw) {
		t.Fatalf("unexpected unresized image response: ct=%q etag=%q len=%d", ct, etag, len(raw))
	}

	// 3. GetImage resized preserving aspect ratio (400x200 -> maxWidth 100 => 100x50)
	resized, rct, retag, err := imgSvc.GetImage(ctx, item.ID, domain.ArtworkTypePrimary, 100, 0, 80)
	if err != nil {
		t.Fatalf("GetImage resized failed: %v", err)
	}
	if rct != "image/jpeg" || retag == "" {
		t.Fatalf("unexpected resized metadata: ct=%q etag=%q", rct, retag)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(resized))
	if err != nil {
		t.Fatalf("DecodeConfig resized failed: %v", err)
	}
	if cfg.Width != 100 || cfg.Height != 50 {
		t.Fatalf("expected 100x50 resized image, got %dx%d", cfg.Width, cfg.Height)
	}

	// Removing original file still serves cached variant from disk!
	if err := os.Remove(art.LocalPath); err != nil {
		t.Fatalf("remove cached original failed: %v", err)
	}
	cachedResized, _, _, err := imgSvc.GetImage(ctx, item.ID, domain.ArtworkTypePrimary, 100, 0, 80)
	if err != nil {
		t.Fatalf("GetImage cached variant failed: %v", err)
	}
	if !bytes.Equal(resized, cachedResized) {
		t.Fatalf("expected identical cached resized bytes")
	}

	// 4. IndexLocalArtwork with PNG
	localPNG := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(localPNG, pngBytes, 0644); err != nil {
		t.Fatalf("write local png failed: %v", err)
	}
	logoArt, err := imgSvc.IndexLocalArtwork(ctx, item.ID, domain.ArtworkTypeLogo, localPNG)
	if err != nil {
		t.Fatalf("IndexLocalArtwork failed: %v", err)
	}
	if logoArt.Width != 300 || logoArt.Height != 150 {
		t.Fatalf("expected 300x150 logo, got %dx%d", logoArt.Width, logoArt.Height)
	}

	// 5. GenerateVideoThumbnail
	vidPath := filepath.Join(t.TempDir(), "sample.mp4")
	createTestVideo(t, vidPath, 2)
	thumbArt, err := imgSvc.GenerateVideoThumbnail(ctx, item.ID, vidPath)
	if err != nil {
		t.Fatalf("GenerateVideoThumbnail failed: %v", err)
	}
	if thumbArt.Tag == "" || thumbArt.Width <= 0 {
		t.Fatalf("unexpected thumb artwork: %+v", thumbArt)
	}
	if _, err := os.Stat(thumbArt.LocalPath); err != nil {
		t.Fatalf("thumb file missing: %v", err)
	}
}

func TestScannerService_MoviesFolderAndLoose_AndPruning(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "scanadmin", domain.RoleAdmin, domain.DefaultUserPermissions())

	moviesDir := t.TempDir()
	// Folder-based movie + local poster + sidecar subtitle
	inceptionDir := filepath.Join(moviesDir, "Inception (2010)")
	inceptionVideo := filepath.Join(inceptionDir, "Inception.2010.1080p.mkv")
	createTestVideo(t, inceptionVideo, 2)
	if err := os.WriteFile(filepath.Join(inceptionDir, "poster.jpg"), makeSolidJPEG(t, 200, 300), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inceptionDir, "Inception.2010.1080p.en.srt"), []byte("1\n00:00:00,000 --> 00:00:01,500\nDream\n\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Loose movie file + stem fanart
	matrixVideo := filepath.Join(moviesDir, "The Matrix (1999).mp4")
	createTestVideo(t, matrixVideo, 2)
	if err := os.WriteFile(filepath.Join(moviesDir, "The Matrix (1999)-fanart.jpg"), makeSolidJPEG(t, 320, 180), 0644); err != nil {
		t.Fatal(err)
	}

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Movies", DevicePath: moviesDir, MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	actSvc := &mockEActivityService{}
	meta := &mockEMetadataClient{
		enabled: true,
		movies: map[string]content.Movie{
			"inception": {
				Id: 27205, Title: "Inception", Overview: "A thief steals secrets.", ReleaseDate: "2010-07-16",
				Genres: []content.Genre{{Name: "Sci-Fi"}},
			},
		},
	}

	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, actSvc, meta)
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}

	items, err := itemRepo.GetByLibraryID(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 movie items (no video-stream child rows), got %d", len(items))
	}

	// Verify movie.FilePath stores the video file path directly
	inception, err := itemRepo.GetByFilePath(ctx, inceptionVideo)
	if err != nil {
		t.Fatalf("GetByFilePath inception failed: %v", err)
	}
	if inception.MediaType != domain.MediaTypeMovie || inception.Title != "Inception" || inception.Year != 2010 {
		t.Fatalf("unexpected inception metadata: %+v", inception)
	}
	if inception.VideoCodec != "h264" || inception.Width != 320 || inception.Height != 180 || inception.RuntimeTicks <= 0 {
		t.Fatalf("unexpected inception probe data: codec=%s %dx%d ticks=%d", inception.VideoCodec, inception.Width, inception.Height, inception.RuntimeTicks)
	}
	if inception.TMDBID == nil || *inception.TMDBID != 27205 {
		t.Fatalf("expected TMDBID 27205, got %v", inception.TMDBID)
	}

	// Verify streams include video, audio, and sidecar subtitle
	streams, err := streamRepo.GetByItemID(ctx, inception.ID)
	if err != nil {
		t.Fatal(err)
	}
	var hasVideo, hasAudio, hasExternalSub bool
	for _, st := range streams {
		switch st.StreamType {
		case domain.StreamTypeVideo:
			hasVideo = true
		case domain.StreamTypeAudio:
			hasAudio = true
		case domain.StreamTypeSubtitle:
			if st.IsExternal && st.Language == "en" {
				hasExternalSub = true
			}
		}
	}
	if !hasVideo || !hasAudio || !hasExternalSub {
		t.Fatalf("expected video, audio, external sub; got %+v", streams)
	}

	// Verify local poster indexed for Inception
	incPoster, err := artworkRepo.GetByItemAndType(ctx, inception.ID, domain.ArtworkTypePrimary)
	if err != nil || incPoster.Tag == "" {
		t.Fatalf("expected primary poster for inception, err=%v", err)
	}

	// Verify loose movie Matrix has fallback ffmpeg thumbnail and fanart backdrop
	matrix, err := itemRepo.GetByFilePath(ctx, matrixVideo)
	if err != nil {
		t.Fatalf("GetByFilePath matrix failed: %v", err)
	}
	if matrix.Title != "The Matrix" || matrix.Year != 1999 {
		t.Fatalf("unexpected matrix title/year: %+v", matrix)
	}
	if _, err := artworkRepo.GetByItemAndType(ctx, matrix.ID, domain.ArtworkTypeBackdrop); err != nil {
		t.Fatalf("expected backdrop for matrix: %v", err)
	}
	if _, err := artworkRepo.GetByItemAndType(ctx, matrix.ID, domain.ArtworkTypeThumb); err != nil {
		t.Fatalf("expected fallback thumb for matrix: %v", err)
	}

	// Verify LastScannedAt updated and activity logged
	updatedLib, err := libRepo.GetByID(ctx, lib.ID)
	if err != nil || updatedLib.LastScannedAt == nil {
		t.Fatalf("expected LastScannedAt to be set, err=%v", err)
	}
	if len(actSvc.logs) < 2 {
		t.Fatalf("expected scan start and completion activity logs, got %d", len(actSvc.logs))
	}

	// Delete loose movie and rescan -> pruned
	if err := os.Remove(matrixVideo); err != nil {
		t.Fatal(err)
	}
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("rescan failed: %v", err)
	}
	if _, err := itemRepo.GetByFilePath(ctx, matrixVideo); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected deleted movie to be pruned, got err=%v", err)
	}
	if _, err := itemRepo.GetByFilePath(ctx, inceptionVideo); err != nil {
		t.Fatalf("expected inception to remain, got err=%v", err)
	}

	// Verify graceful no-op when metadataClient == nil and TMDB_READ_TOKEN is empty
	t.Setenv("TMDB_READ_TOKEN", "")
	noopScanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, nil)
	if err := noopScanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("noop scanner failed: %v", err)
	}
}

func TestScannerService_Series3LevelHierarchy_AndPruning(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "tvadmin", domain.RoleAdmin, domain.DefaultUserPermissions())

	stillSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(makeSolidJPEG(t, 320, 180))
	}))
	defer stillSrv.Close()

	tvDir := t.TempDir()
	showDir := filepath.Join(tvDir, "Breaking Bad (2008)")
	ep1Path := filepath.Join(showDir, "Season 01", "Breaking.Bad.S01E01.mkv")
	ep2Path := filepath.Join(showDir, "Season 02", "Breaking.Bad.S02E01.mkv")
	createTestVideo(t, ep1Path, 2)
	createTestVideo(t, ep2Path, 2)

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "TV Shows", DevicePath: tvDir, MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	meta := &mockEMetadataClient{
		enabled: true,
		shows: map[string]content.Show{
			"breaking bad": {Id: 1396, Name: "Breaking Bad", Overview: "Chemistry teacher.", FirstAirDate: "2008-01-20"},
		},
		seasons: map[int]content.SeriesDetails{
			1: {Id: 3572, Name: "Season 1", SeasonNumber: 1},
			2: {Id: 3573, Name: "Season 2", SeasonNumber: 2},
		},
		episodes: map[string]content.SeriesDetails{
			formatSeasonEpKey(1, 1): {Id: 62085, Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1, StillPath: stillSrv.URL + "/s1e1.jpg"},
			formatSeasonEpKey(2, 1): {Id: 62092, Name: "Seven Thirty-Seven", SeasonNumber: 2, EpisodeNumber: 1},
		},
	}

	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, meta)
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary series failed: %v", err)
	}

	series, err := itemRepo.FindSeriesByPath(ctx, lib.ID, showDir)
	if err != nil {
		t.Fatalf("FindSeriesByPath failed: %v", err)
	}
	if series.MediaType != domain.MediaTypeSeries || series.Title != "Breaking Bad" {
		t.Fatalf("unexpected series: %+v", series)
	}

	s1, err := itemRepo.FindSeason(ctx, series.ID, 1)
	if err != nil {
		t.Fatalf("FindSeason 1 failed: %v", err)
	}
	if s1.FilePath != "" || s1.ParentID == nil || *s1.ParentID != series.ID || s1.SeriesID == nil || *s1.SeriesID != series.ID {
		t.Fatalf("unexpected season 1 hierarchy/filepath: %+v", s1)
	}

	s2, err := itemRepo.FindSeason(ctx, series.ID, 2)
	if err != nil {
		t.Fatalf("FindSeason 2 failed: %v", err)
	}
	if s2.FilePath != "" {
		t.Fatalf("season 2 file_path must be empty, got %q", s2.FilePath)
	}

	ep1, err := itemRepo.GetByFilePath(ctx, ep1Path)
	if err != nil {
		t.Fatalf("GetByFilePath ep1 failed: %v", err)
	}
	if ep1.Title != "Pilot" || ep1.ParentID == nil || *ep1.ParentID != s1.ID || ep1.SeriesID == nil || *ep1.SeriesID != series.ID {
		t.Fatalf("unexpected ep1: %+v", ep1)
	}

	// Delete Season 2 episode and rescan -> Season 2 pruned, Season 1 & Series stay
	if err := os.Remove(ep2Path); err != nil {
		t.Fatal(err)
	}
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := itemRepo.FindSeason(ctx, series.ID, 2); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected season 2 pruned, got err=%v", err)
	}
	if _, err := itemRepo.FindSeason(ctx, series.ID, 1); err != nil {
		t.Fatalf("expected season 1 to remain, got err=%v", err)
	}

	// Delete Season 1 episode and rescan -> Season 1 & Series both pruned
	if err := os.Remove(ep1Path); err != nil {
		t.Fatal(err)
	}
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := itemRepo.FindSeason(ctx, series.ID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected season 1 pruned, got err=%v", err)
	}
	if _, err := itemRepo.FindSeriesByPath(ctx, lib.ID, showDir); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected series pruned, got err=%v", err)
	}
}

func TestWatcherService_DebounceCreateAndDelete(t *testing.T) {
	watchDir := t.TempDir()
	libRepo := &mockELibraryRepo{
		libs: []domain.MediaLibrary{
			{ID: 7, Name: "Watched", DevicePath: watchDir, MediaType: domain.LibraryTypeMovies, ScanEnabled: true},
		},
	}
	scanCh := make(chan int64, 10)
	scanner := &mockEScannerService{scanCh: scanCh}

	watcher := services.NewWatcherService(libRepo, scanner, 60)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := watcher.Start(ctx); err != nil {
		t.Fatalf("watcher.Start failed: %v", err)
	}
	defer func() { _ = watcher.Stop() }()

	// Rapidly create a subdir and file -> coalesced into 1 scan after ~3s debounce
	subDir := filepath.Join(watchDir, "New Movie (2024)")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	movieFile := filepath.Join(subDir, "movie.mkv")
	if err := os.WriteFile(movieFile, []byte("fake"), 0644); err != nil {
		t.Fatal(err)
	}

	select {
	case id := <-scanCh:
		t.Fatalf("unexpected early scan for library %d before 3s debounce", id)
	case <-time.After(1500 * time.Millisecond):
	}

	select {
	case id := <-scanCh:
		if id != 7 {
			t.Fatalf("expected scan for library 7, got %d", id)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for debounced create scan")
	}

	// Delete file and verify debounced scan triggers again
	if err := os.Remove(movieFile); err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-scanCh:
		if id != 7 {
			t.Fatalf("expected scan for library 7 on delete, got %d", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for debounced delete scan")
	}
}

func TestLibraryService_ACL_State_Collections_Playlists(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	userRepo := sqlite.NewUserRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	stateRepo := sqlite.NewUserMediaStateRepository(db)
	colRepo := sqlite.NewCollectionRepository(db)
	plRepo := sqlite.NewPlaylistRepository(db)

	admin := createTestUser(t, db, "libadmin", domain.RoleAdmin, domain.DefaultUserPermissions())
	restrictedPerms := domain.DefaultUserPermissions()
	restrictedPerms.AllLibraries = false
	restrictedUser := createTestUser(t, db, "restricted", domain.RoleUser, restrictedPerms)
	otherUser := createTestUser(t, db, "other", domain.RoleUser, domain.DefaultUserPermissions())

	libA, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Allowed Movies", DevicePath: t.TempDir(), MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	libB, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Secret Series", DevicePath: t.TempDir(), MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := userRepo.SetLibraryAccess(ctx, restrictedUser.ID, []int64{libA.ID}); err != nil {
		t.Fatal(err)
	}

	movA, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: libA.ID, MediaType: domain.MediaTypeMovie, Title: "Allowed Film", FilePath: "/a/film.mkv", Genres: []string{"Action"}, RuntimeTicks: 10000000,
	})
	if err != nil {
		t.Fatal(err)
	}

	seriesB, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: libB.ID, MediaType: domain.MediaTypeSeries, Title: "Secret Show", FilePath: "/b/show", Genres: []string{"Drama"},
	})
	if err != nil {
		t.Fatal(err)
	}
	seasonB, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: libB.ID, ParentID: &seriesB.ID, SeriesID: &seriesB.ID, MediaType: domain.MediaTypeSeason, Title: "Season 1", SeasonNumber: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	epB1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: libB.ID, ParentID: &seasonB.ID, SeriesID: &seriesB.ID, MediaType: domain.MediaTypeEpisode, Title: "Ep 1", SeasonNumber: 1, EpisodeNumber: 1, FilePath: "/b/show/s01e01.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}
	epB2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: libB.ID, ParentID: &seasonB.ID, SeriesID: &seriesB.ID, MediaType: domain.MediaTypeEpisode, Title: "Ep 2", SeasonNumber: 1, EpisodeNumber: 2, FilePath: "/b/show/s01e02.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}

	mockWatcher := &mockEWatcherService{}
	libSvc := services.NewLibraryService(libRepo, itemRepo, streamRepo, artworkRepo, stateRepo, colRepo, plRepo, userRepo, nil, mockWatcher)

	// ACL checks
	libsForRestricted, err := libSvc.GetLibraries(ctx, restrictedUser)
	if err != nil || len(libsForRestricted) != 1 || libsForRestricted[0].ID != libA.ID {
		t.Fatalf("expected only libA for restricted user, got %+v err=%v", libsForRestricted, err)
	}

	if _, err := libSvc.GetLibraryByUUID(ctx, restrictedUser, libB.UUID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for libB UUID, got %v", err)
	}
	if _, err := libSvc.GetItem(ctx, restrictedUser, epB1.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for epB1, got %v", err)
	}
	gotA, err := libSvc.GetItemByUUID(ctx, restrictedUser, movA.UUID)
	if err != nil || gotA.ID != movA.ID {
		t.Fatalf("expected movA by UUID, got %+v err=%v", gotA, err)
	}

	items, total, err := libSvc.QueryItems(ctx, restrictedUser, repository.ItemFilter{Recursive: true})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != movA.ID {
		t.Fatalf("expected only movA in QueryItems, got total=%d items=%+v err=%v", total, items, err)
	}

	genres, err := libSvc.GetGenres(ctx, restrictedUser, nil)
	if err != nil || len(genres) != 1 || genres[0] != "Action" {
		t.Fatalf("expected [Action] genres, got %v err=%v", genres, err)
	}

	// User state: progress, played, favorite, ContinueWatching, NextUp
	st, err := libSvc.UpdateProgress(ctx, restrictedUser, movA.ID, 500000)
	if err != nil || st.PositionTicks != 500000 {
		t.Fatalf("UpdateProgress failed: %+v err=%v", st, err)
	}

	cw, err := libSvc.GetContinueWatching(ctx, restrictedUser, 10)
	if err != nil || len(cw) != 1 || cw[0].ID != movA.ID {
		t.Fatalf("GetContinueWatching failed: %+v err=%v", cw, err)
	}

	st, err = libSvc.SetFavorite(ctx, restrictedUser, movA.ID, true)
	if err != nil || !st.IsFavorite {
		t.Fatalf("SetFavorite failed: %+v err=%v", st, err)
	}

	// Admin marks epB1 played -> NextUp should return epB2!
	if _, err := libSvc.SetPlayed(ctx, admin, epB1.ID, true); err != nil {
		t.Fatal(err)
	}
	nextUp, err := libSvc.GetNextUp(ctx, admin, &seriesB.ID, 10)
	if err != nil || len(nextUp) != 1 || nextUp[0].ID != epB2.ID {
		t.Fatalf("GetNextUp expected epB2, got %+v err=%v", nextUp, err)
	}

	// Seasons & Episodes
	seasons, err := libSvc.GetSeasons(ctx, admin, seriesB.ID)
	if err != nil || len(seasons) != 1 {
		t.Fatalf("GetSeasons failed: %+v err=%v", seasons, err)
	}
	sNum := 1
	eps, err := libSvc.GetEpisodes(ctx, admin, seriesB.ID, &sNum)
	if err != nil || len(eps) != 2 {
		t.Fatalf("GetEpisodes failed: %+v err=%v", eps, err)
	}

	// Collections CRUD + ACL enforcement
	if _, err := libSvc.CreateCollection(ctx, restrictedUser, "Forbidden Col", "", []int64{epB1.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden creating collection with forbidden item, got %v", err)
	}
	col, err := libSvc.CreateCollection(ctx, admin, "Favorites", "Top picks", []int64{movA.ID, epB1.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Restricted user sees only movA in collection (epB1 filtered out)
	_, colItemsRestricted, err := libSvc.GetCollection(ctx, restrictedUser, col.ID)
	if err != nil || len(colItemsRestricted) != 1 || colItemsRestricted[0].ID != movA.ID {
		t.Fatalf("expected restricted user to see only movA in collection, got %+v err=%v", colItemsRestricted, err)
	}
	// Non-owner restricted user cannot modify/delete admin's collection
	if err := libSvc.AddCollectionItems(ctx, restrictedUser, col.ID, []int64{movA.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden adding items to someone else's collection, got %v", err)
	}
	if err := libSvc.DeleteCollection(ctx, restrictedUser, col.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden deleting someone else's collection, got %v", err)
	}
	_, colItems, err := libSvc.GetCollectionByUUID(ctx, admin, col.UUID)
	if err != nil || len(colItems) != 2 {
		t.Fatalf("GetCollectionByUUID failed for admin: %+v err=%v", colItems, err)
	}
	if err := libSvc.RemoveCollectionItems(ctx, admin, col.ID, []int64{movA.ID, epB1.ID}); err != nil {
		t.Fatal(err)
	}
	if err := libSvc.DeleteCollection(ctx, admin, col.ID); err != nil {
		t.Fatal(err)
	}

	// Playlists CRUD + owner & library ACL enforcement
	if _, err := libSvc.CreatePlaylist(ctx, restrictedUser, "Forbidden PL", "video", []int64{epB1.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden creating playlist with forbidden item, got %v", err)
	}
	pl, err := libSvc.CreatePlaylist(ctx, restrictedUser, "Watch Later", "video", []int64{movA.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := libSvc.AddPlaylistItems(ctx, restrictedUser, pl.ID, []int64{epB1.ID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden adding forbidden item to playlist, got %v", err)
	}
	if _, _, err := libSvc.GetPlaylist(ctx, otherUser, pl.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for otherUser playlist access, got %v", err)
	}
	_, plItems, err := libSvc.GetPlaylistByUUID(ctx, restrictedUser, pl.UUID)
	if err != nil || len(plItems) != 1 {
		t.Fatalf("GetPlaylistByUUID failed: %+v err=%v", plItems, err)
	}
	if err := libSvc.DeletePlaylist(ctx, restrictedUser, pl.ID); err != nil {
		t.Fatal(err)
	}

	// AddLibrary / DeleteLibrary notify watcher
	newLib, err := libSvc.AddLibrary(ctx, admin, "Added", t.TempDir(), domain.LibraryTypeMovies, "desc")
	if err != nil {
		t.Fatal(err)
	}
	if err := libSvc.DeleteLibrary(ctx, newLib.ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(mockWatcher.added, newLib.ID) || !slices.Contains(mockWatcher.removed, newLib.ID) {
		t.Fatalf("expected watcher AddLibrary and DeleteLibrary notifications, added=%v removed=%v", mockWatcher.added, mockWatcher.removed)
	}
}

func TestMediaService_Permissions_Subtitles_And_Reaper(t *testing.T) {
	ctx := context.Background()
	vidDir := t.TempDir()
	vidPath := filepath.Join(vidDir, "test.mkv")
	createTestVideoWithEmbeddedSub(t, vidPath, 4)

	sidecarPath := filepath.Join(vidDir, "test.en.srt")
	if err := os.WriteFile(sidecarPath, []byte("1\n00:00:00,000 --> 00:00:02,000\nHello Sidecar\n\n"), 0644); err != nil {
		t.Fatal(err)
	}

	itemRepo := &mockEMediaItemRepo{
		items: map[int64]*domain.MediaItem{
			1: {
				ID:           1,
				UUID:         domain.NewUUID(),
				LibraryID:    10,
				MediaType:    domain.MediaTypeMovie,
				Title:        "Test Stream",
				FilePath:     vidPath,
				Container:    "mkv",
				VideoCodec:   "h264",
				AudioCodec:   "aac",
				Width:        320,
				Height:       180,
				Bitrate:      500000,
				RuntimeTicks: 40000000,
			},
		},
	}
	streamRepo := &mockEMediaStreamRepo{
		streams: map[int64][]domain.MediaStream{
			1: {
				{ItemID: 1, StreamIndex: 0, StreamType: domain.StreamTypeVideo, Codec: "h264", Width: 320, Height: 180},
				{ItemID: 1, StreamIndex: 1, StreamType: domain.StreamTypeAudio, Codec: "aac", IsDefault: true},
				{ItemID: 1, StreamIndex: 2, StreamType: domain.StreamTypeSubtitle, Codec: "subrip", Language: "eng"},
				{ItemID: 1, StreamIndex: 3, StreamType: domain.StreamTypeSubtitle, Codec: "hdmv_pgs_subtitle", Language: "jpn"},
				{ItemID: 1, StreamIndex: 4, StreamType: domain.StreamTypeSubtitle, Codec: "srt", Language: "en", IsExternal: true, ExternalPath: sidecarPath},
			},
		},
	}
	userRepo := &mockEUserRepo{
		access: map[int64][]int64{
			2: {99}, // denied library 10
		},
	}
	actSvc := &mockEActivityService{}
	cfg := &config.Config{
		CacheDir: t.TempDir(),
		Transcoding: config.TranscodingConfig{
			HWAccel:            "none",
			DefaultPreset:      "ultrafast",
			IdleTimeoutMinutes: 10,
		},
	}
	cfg.ApplyDefaults()

	mediaSvc := services.NewMediaService(itemRepo, streamRepo, userRepo, actSvc, cfg)
	defer mediaSvc.StopAllSessions()

	// 1. Library ACL denied
	restrictedUser := &domain.User{
		ID: 2, Username: "noaccess", Role: domain.RoleUser, IsApproved: true,
		Permissions: domain.UserPermissions{AllowDirectPlay: true, AllowTranscoding: true, AllLibraries: false},
	}
	if _, err := mediaSvc.GetPlaybackInfo(ctx, restrictedUser, services.PlaybackRequest{ItemID: 1}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
	if _, err := mediaSvc.GetDirectPlayFilePath(ctx, restrictedUser, 1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden on GetDirectPlayFilePath, got %v", err)
	}

	// 2. Transcoding forbidden when transcode required (bitrate cap or image subtitle)
	noTranscodeUser := &domain.User{
		ID: 3, Username: "notranscode", Role: domain.RoleUser, IsApproved: true,
		Permissions: domain.UserPermissions{AllowDirectPlay: true, AllowTranscoding: false, MaxBitrate: 100000, AllLibraries: true},
	}
	if _, err := mediaSvc.GetPlaybackInfo(ctx, noTranscodeUser, services.PlaybackRequest{ItemID: 1}); !errors.Is(err, domain.ErrTranscodingForbidden) {
		t.Fatalf("expected ErrTranscodingForbidden for bitrate cap, got %v", err)
	}

	pgsIdx := 3
	noTranscodeUnlimited := &domain.User{
		ID: 4, Username: "notranscode2", Role: domain.RoleUser, IsApproved: true,
		Permissions: domain.UserPermissions{AllowDirectPlay: true, AllowTranscoding: false, AllLibraries: true},
	}
	if _, err := mediaSvc.GetPlaybackInfo(ctx, noTranscodeUnlimited, services.PlaybackRequest{ItemID: 1, SubtitleStreamIndex: &pgsIdx}); !errors.Is(err, domain.ErrTranscodingForbidden) {
		t.Fatalf("expected ErrTranscodingForbidden for PGS subtitle burn-in, got %v", err)
	}

	// 3. DirectPlay forbidden on GetDirectPlayFilePath
	noDPUser := &domain.User{
		ID: 5, Username: "nodp", Role: domain.RoleUser, IsApproved: true,
		Permissions: domain.UserPermissions{AllowDirectPlay: false, AllowTranscoding: true, AllLibraries: true},
	}
	if _, err := mediaSvc.GetDirectPlayFilePath(ctx, noDPUser, 1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when AllowDirectPlay is false, got %v", err)
	}

	// 4. Smart playback decision: DirectPlay when container+video+audio supported
	admin := &domain.User{
		ID: 1, Username: "admin", Role: domain.RoleAdmin, IsApproved: true,
		Permissions: domain.DefaultUserPermissions(),
	}
	dpInfo, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{
		ItemID:              1,
		SupportedContainers: []string{"mkv", "mp4"},
		SupportedVideo:      []string{"h264"},
		SupportedAudio:      []string{"aac"},
	})
	if err != nil || dpInfo.PlayMethod != "DirectPlay" {
		t.Fatalf("expected DirectPlay, got %+v err=%v", dpInfo, err)
	}

	// 5. Subtitle extraction (embedded, sidecar, and image subtitle rejection)
	embVTT, ct, err := mediaSvc.GetSubtitleContent(ctx, admin, 1, 2, "vtt")
	if err != nil || !strings.Contains(ct, "text/vtt") || !strings.Contains(string(embVTT), "Hello Embedded") {
		t.Fatalf("embedded subtitle extraction failed: ct=%q body=%q err=%v", ct, string(embVTT), err)
	}

	sideVTT, ct2, err := mediaSvc.GetSubtitleContent(ctx, admin, 1, 4, "vtt")
	if err != nil || !strings.Contains(ct2, "text/vtt") || !strings.Contains(string(sideVTT), "Hello Sidecar") {
		t.Fatalf("sidecar subtitle conversion failed: ct=%q body=%q err=%v", ct2, string(sideVTT), err)
	}

	if _, _, err := mediaSvc.GetSubtitleContent(ctx, admin, 1, 3, "vtt"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for image-based subtitle, got %v", err)
	}

	// 6. Real Transcode session, CheckSessionAccess, StopUserSession, Master playlist template, StreamFile, and Idle Reaping
	// Also verify negative PlaybackSeconds is clamped cleanly.
	transInfo, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{
		ItemID:          1,
		PlayMethod:      "Transcode",
		PlaybackSeconds: -10,
		Preset:          "ultrafast",
		DeviceID:        "dev-1",
		ClientName:      "TestClient",
	})
	if err != nil || transInfo.PlayMethod != "Transcode" || transInfo.SessionID == "" {
		t.Fatalf("Transcode GetPlaybackInfo failed: %+v err=%v", transInfo, err)
	}

	// CheckSessionAccess checks ownership and item binding
	if err := mediaSvc.CheckSessionAccess("nonexistent", admin, 1); !errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}
	if err := mediaSvc.CheckSessionAccess(transInfo.SessionID, restrictedUser, 1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner user, got %v", err)
	}
	if err := mediaSvc.CheckSessionAccess(transInfo.SessionID, admin, 999); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for mismatched itemID, got %v", err)
	}
	if err := mediaSvc.CheckSessionAccess(transInfo.SessionID, admin, 1); err != nil {
		t.Fatalf("expected CheckSessionAccess to succeed for owner/admin, got %v", err)
	}
	if err := mediaSvc.StopUserSession(transInfo.SessionID, restrictedUser); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner StopUserSession, got %v", err)
	}

	playlist, err := mediaSvc.GetMasterPlaylist(transInfo.SessionID, "/jellyfin/Videos/1/hls/{segment}/stream.ts?api_key=abc%20123")
	if err != nil || !strings.Contains(playlist, "#EXTM3U") || !strings.Contains(playlist, "/jellyfin/Videos/1/hls/0/stream.ts?api_key=abc%20123") {
		t.Fatalf("GetMasterPlaylist failed: %q err=%v", playlist, err)
	}

	segPath, err := mediaSvc.GetStreamFile(transInfo.SessionID, 0)
	if err != nil {
		t.Fatalf("GetStreamFile failed: %v", err)
	}
	if _, err := os.Stat(segPath); err != nil {
		t.Fatalf("segment file missing: %v", err)
	}
	sessionDir := filepath.Dir(segPath)

	sessions := mediaSvc.GetAllSessions()
	if len(sessions) != 1 || sessions[0].DeviceID != "dev-1" {
		t.Fatalf("unexpected active sessions: %+v", sessions)
	}

	// StartReaper cleanly starts and cancels under -race
	reaperCtx, reaperCancel := context.WithCancel(context.Background())
	var reaperDone atomic.Bool
	go func() {
		mediaSvc.StartReaper(reaperCtx)
		reaperDone.Store(true)
	}()
	reaperCancel()
	deadline := time.Now().Add(2 * time.Second)
	for !reaperDone.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !reaperDone.Load() {
		t.Fatal("StartReaper did not exit on context cancel")
	}

	// Idle reaping reaps stale sessions and destroys transcode dir
	type idleReaper interface {
		ReapIdleSessions(maxIdle time.Duration) int
	}
	rSvc := mediaSvc.(idleReaper)
	time.Sleep(30 * time.Millisecond)
	reaped := rSvc.ReapIdleSessions(10 * time.Millisecond)
	if reaped != 1 || len(mediaSvc.GetAllSessions()) != 0 {
		t.Fatalf("expected 1 reaped session and 0 remaining, got reaped=%d remaining=%d", reaped, len(mediaSvc.GetAllSessions()))
	}
	if _, statErr := os.Stat(sessionDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected session dir %s to be removed on reap, err=%v", sessionDir, statErr)
	}

	// StopDeviceSessions test
	transInfo2, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{
		ItemID:     1,
		PlayMethod: "Remux",
		DeviceID:   "dev-2",
	})
	if err != nil {
		t.Fatalf("Remux GetPlaybackInfo failed: %v", err)
	}
	if len(mediaSvc.GetAllSessions()) != 1 {
		t.Fatalf("expected 1 session before StopDeviceSessions")
	}
	mediaSvc.StopDeviceSessions(admin.ID, "dev-2")
	if len(mediaSvc.GetAllSessions()) != 0 {
		t.Fatalf("expected 0 sessions after StopDeviceSessions")
	}
	if err := mediaSvc.StopSession(transInfo2.SessionID); !errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}

	// StopUserSession succeeds for owner
	transInfo3, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{
		ItemID:     1,
		PlayMethod: "Remux",
		DeviceID:   "dev-3",
	})
	if err != nil {
		t.Fatalf("Remux GetPlaybackInfo failed: %v", err)
	}
	if err := mediaSvc.StopUserSession(transInfo3.SessionID, admin); err != nil {
		t.Fatalf("StopUserSession failed for owner: %v", err)
	}
	if len(mediaSvc.GetAllSessions()) != 0 {
		t.Fatalf("expected 0 sessions after StopUserSession")
	}
}

func TestScannerService_ConcurrentSameLibrary_Serialized(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "concadmin", domain.RoleAdmin, domain.DefaultUserPermissions())

	tvDir := t.TempDir()
	epPath := filepath.Join(tvDir, "Show (2020)", "Season 01", "Show.S01E01.mkv")
	createTestVideo(t, epPath, 2)

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Concurrent TV", DevicePath: tvDir, MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, nil)

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := scanner.ScanLibrary(ctx, lib); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ScanLibrary failed: %v", err)
	}
}
