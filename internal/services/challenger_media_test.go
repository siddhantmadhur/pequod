package services_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/services"
	"github.com/siddhantmadhur/pequod/pkg/content/tmdb"
)

func TestChallengerShard2_ScannerMoviesLooseVsFolder_AndDeleteAll(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "c_scan_admin", domain.RoleAdmin, domain.DefaultUserPermissions())

	moviesDir := t.TempDir()
	// Folder movie with generic filename inside named folder
	folderVid := filepath.Join(moviesDir, "Blade Runner (1982)", "movie.mkv")
	createTestVideo(t, folderVid, 2)

	// Loose movie file
	looseVid := filepath.Join(moviesDir, "Alien (1979).mp4")
	createTestVideo(t, looseVid, 2)

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Movies", DevicePath: moviesDir, MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ensure missing TMDB_READ_TOKEN is a graceful no-op
	t.Setenv("TMDB_READ_TOKEN", "")
	if (tmdb.Client{ApiKey: ""}).IsEnabled() {
		t.Fatal("expected tmdb.Client with empty key to have IsEnabled()==false")
	}

	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, nil)

	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}

	br, err := itemRepo.GetByFilePath(ctx, folderVid)
	if err != nil {
		t.Fatalf("expected folder movie %s: %v", folderVid, err)
	}
	if br.Title != "Blade Runner" || br.Year != 1982 {
		t.Fatalf("expected Blade Runner (1982), got title=%q year=%d", br.Title, br.Year)
	}

	al, err := itemRepo.GetByFilePath(ctx, looseVid)
	if err != nil {
		t.Fatalf("expected loose movie %s: %v", looseVid, err)
	}
	if al.Title != "Alien" || al.Year != 1979 {
		t.Fatalf("expected Alien (1979), got title=%q year=%d", al.Title, al.Year)
	}

	// Delete ALL files in library and rescan -> len(existingPaths)==0 guard must prune all without SQL error
	if err := os.RemoveAll(filepath.Join(moviesDir, "Blade Runner (1982)")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(looseVid); err != nil {
		t.Fatal(err)
	}

	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary after deleting all files failed: %v", err)
	}

	remaining, err := itemRepo.GetByLibraryID(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected 0 items after deleting all files, got %d: %+v", len(remaining), remaining)
	}
}

func TestChallengerShard2_ScannerSeries_MissingSeasonFolder_MultiDigit_AndPrune(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "c_tv_admin", domain.RoleAdmin, domain.DefaultUserPermissions())

	tvDir := t.TempDir()
	showDir := filepath.Join(tvDir, "Long Show (2015)")
	// Episodes directly under showDir (no Season folder!) using S10E12 and 1x02
	ep1x02 := filepath.Join(showDir, "Long.Show.1x02.mkv")
	epS10E12 := filepath.Join(showDir, "Long.Show.S10E12.mkv")
	createTestVideo(t, ep1x02, 2)
	createTestVideo(t, epS10E12, 2)

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "TV", DevicePath: tvDir, MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("TMDB_READ_TOKEN", "")
	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, nil)

	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}

	series, err := itemRepo.FindSeriesByPath(ctx, lib.ID, showDir)
	if err != nil {
		t.Fatalf("FindSeriesByPath failed: %v", err)
	}

	s1, err := itemRepo.FindSeason(ctx, series.ID, 1)
	if err != nil {
		t.Fatalf("expected Season 1 from 1x02: %v", err)
	}
	s10, err := itemRepo.FindSeason(ctx, series.ID, 10)
	if err != nil {
		t.Fatalf("expected Season 10 from S10E12: %v", err)
	}

	it1, err := itemRepo.GetByFilePath(ctx, ep1x02)
	if err != nil {
		t.Fatal(err)
	}
	if it1.SeasonNumber != 1 || it1.EpisodeNumber != 2 || it1.ParentID == nil || *it1.ParentID != s1.ID {
		t.Fatalf("unexpected 1x02 item: %+v", it1)
	}

	it10, err := itemRepo.GetByFilePath(ctx, epS10E12)
	if err != nil {
		t.Fatal(err)
	}
	if it10.SeasonNumber != 10 || it10.EpisodeNumber != 12 || it10.ParentID == nil || *it10.ParentID != s10.ID {
		t.Fatalf("unexpected S10E12 item: %+v", it10)
	}

	// Delete S10E12 -> Season 10 pruned, Season 1 and Series remain
	if err := os.Remove(epS10E12); err != nil {
		t.Fatal(err)
	}
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	if _, err := itemRepo.FindSeason(ctx, series.ID, 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected Season 10 pruned, got err=%v", err)
	}
	if _, err := itemRepo.FindSeason(ctx, series.ID, 1); err != nil {
		t.Fatalf("expected Season 1 to remain, got err=%v", err)
	}

	// Delete last remaining episode 1x02 -> Season 1 and Series both pruned
	if err := os.Remove(ep1x02); err != nil {
		t.Fatal(err)
	}
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	items, err := itemRepo.GetByLibraryID(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("expected all series/seasons/episodes pruned when library emptied, got %d items: %+v", len(items), items)
	}
}

func TestChallengerShard2_ScannerSeries_SpecialsS00InSeasonFolder_Regression(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	libRepo := sqlite.NewLibraryRepository(db)
	admin := createTestUser(t, db, "c_spec_admin", domain.RoleAdmin, domain.DefaultUserPermissions())

	tvDir := t.TempDir()
	showDir := filepath.Join(tvDir, "Show S01")
	specialPath := filepath.Join(showDir, "Show.S00E01.mkv")
	createTestVideo(t, specialPath, 2)

	lib, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "TV Specials", DevicePath: tvDir, MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("TMDB_READ_TOKEN", "")
	imgSvc := services.NewImageService(artworkRepo, t.TempDir())
	scanner := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libRepo, imgSvc, nil, nil)
	if err := scanner.ScanLibrary(ctx, lib); err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}

	ep, err := itemRepo.GetByFilePath(ctx, specialPath)
	if err != nil {
		t.Fatal(err)
	}
	if ep.SeasonNumber != 0 || ep.EpisodeNumber != 1 {
		t.Fatalf("expected S00E01 to be parsed as Season=0, Episode=1, got Season=%d Episode=%d", ep.SeasonNumber, ep.EpisodeNumber)
	}
}

func TestChallengerShard2_WatcherService_RapidBurstsAndRecreatedSubdir(t *testing.T) {
	t.Run("RapidCreateRenameDeleteBurst", func(t *testing.T) {
		watchDir := t.TempDir()
		libRepo := &mockELibraryRepo{
			libs: []domain.MediaLibrary{
				{ID: 11, Name: "BurstLib", DevicePath: watchDir, MediaType: domain.LibraryTypeMovies, ScanEnabled: true},
			},
		}
		scanCh := make(chan int64, 20)
		scanner := &mockEScannerService{scanCh: scanCh}

		watcher := services.NewWatcherService(libRepo, scanner, 60)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("watcher.Start failed: %v", err)
		}
		defer func() { _ = watcher.Stop() }()

		// Burst of 20 rapid create/rename/delete operations within 200ms
		for i := 0; i < 20; i++ {
			p1 := filepath.Join(watchDir, "burst_tmp.mkv")
			p2 := filepath.Join(watchDir, "burst_renamed.mkv")
			if err := os.WriteFile(p1, []byte("x"), 0644); err != nil {
				t.Fatal(err)
			}
			_ = os.Rename(p1, p2)
			_ = os.Remove(p2)
			time.Sleep(5 * time.Millisecond)
		}

		// Should coalesce into a single debounced scan after ~3s
		select {
		case id := <-scanCh:
			if id != 11 {
				t.Fatalf("expected library 11 scan, got %d", id)
			}
		case <-time.After(6 * time.Second):
			t.Fatal("timed out waiting for coalesced burst scan")
		}
	})

	t.Run("RecreatedSubdirStillWatched_Regression", func(t *testing.T) {
		// Regression test: deleting a watched subdir leaves its path in watchedPaths;
		// recreating the same subdir path later skips fsWatcher.Add because alreadyWatched==true,
		// so new files placed inside the recreated subdir are never detected.
		watchDir := t.TempDir()
		seasonDir := filepath.Join(watchDir, "MyShow", "Season 1")
		if err := os.MkdirAll(seasonDir, 0755); err != nil {
			t.Fatal(err)
		}

		libRepo := &mockELibraryRepo{
			libs: []domain.MediaLibrary{
				{ID: 12, Name: "TVWatched", DevicePath: watchDir, MediaType: domain.LibraryTypeSeries, ScanEnabled: true},
			},
		}
		scanCh := make(chan int64, 20)
		scanner := &mockEScannerService{scanCh: scanCh}

		watcher := services.NewWatcherService(libRepo, scanner, 60)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		if err := watcher.Start(ctx); err != nil {
			t.Fatalf("watcher.Start failed: %v", err)
		}
		defer func() { _ = watcher.Stop() }()

		// 1. Delete Season 1 directory and wait for debounce scan
		if err := os.RemoveAll(seasonDir); err != nil {
			t.Fatal(err)
		}
		select {
		case <-scanCh:
		case <-time.After(6 * time.Second):
			t.Fatal("timed out waiting for delete scan")
		}

		// 2. Recreate Season 1 directory and wait for its creation debounce scan
		if err := os.MkdirAll(seasonDir, 0755); err != nil {
			t.Fatal(err)
		}
		select {
		case <-scanCh:
		case <-time.After(6 * time.Second):
			t.Fatal("timed out waiting for recreate dir scan")
		}

		// Drain any extra queued notifications
		for len(scanCh) > 0 {
			<-scanCh
		}

		// 3. Create an episode file inside the recreated Season 1 directory
		epFile := filepath.Join(seasonDir, "MyShow.S01E01.mkv")
		if err := os.WriteFile(epFile, []byte("video"), 0644); err != nil {
			t.Fatal(err)
		}

		select {
		case id := <-scanCh:
			if id != 12 {
				t.Fatalf("expected scan for library 12, got %d", id)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("watcher missed file created inside recreated subdirectory (stale watchedPaths)")
		}
	})
}

func TestChallengerShard2_MediaItemRepository_QueryItemsAndNextUp(t *testing.T) {
	ctx := context.Background()
	db := setupTestDB(t)

	libRepo := sqlite.NewLibraryRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	stateRepo := sqlite.NewUserMediaStateRepository(db)

	user := createTestUser(t, db, "c_repo_user", domain.RoleUser, domain.DefaultUserPermissions())
	lib1, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Lib1", DevicePath: t.TempDir(), MediaType: domain.LibraryTypeMovies, OwnerID: user.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	lib2, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name: "Lib2", DevicePath: t.TempDir(), MediaType: domain.LibraryTypeSeries, OwnerID: user.ID, ScanEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	mov1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib1.ID, MediaType: domain.MediaTypeMovie, Title: "Alpha Movie",
		Genres: []string{"Action", "Sci-Fi"}, Year: 2020, CommunityRating: 8.5, FilePath: "/l1/alpha.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}
	mov2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib1.ID, MediaType: domain.MediaTypeMovie, Title: "Beta Movie",
		Genres: []string{"Drama"}, Year: 2022, CommunityRating: 7.0, FilePath: "/l1/beta.mkv",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Empty slices with EnforceLibraryACL=false vs EnforceLibraryACL=true
	items, total, err := itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID:            user.ID,
		LibraryIDs:        []int64{},
		MediaTypes:        []string{},
		Genres:            []string{},
		EnforceLibraryACL: false,
		Recursive:         true,
	})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("empty slices without ACL failed: total=%d len=%d err=%v", total, len(items), err)
	}

	itemsACL, totalACL, err := itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID:            user.ID,
		LibraryIDs:        []int64{},
		EnforceLibraryACL: true,
		Recursive:         true,
	})
	if err != nil || totalACL != 0 || len(itemsACL) != 0 {
		t.Fatalf("empty LibraryIDs with EnforceLibraryACL=true should return 0 items, got total=%d len=%d err=%v", totalACL, len(itemsACL), err)
	}

	// SQL injection resistance on SearchTerm, SortBy, SortOrder
	sqliPayloads := []string{
		"'; DROP TABLE media_items; --",
		`" OR 1=1 --`,
		"alpha%' UNION SELECT 1,2,3 --",
	}
	for _, payload := range sqliPayloads {
		res, tot, qErr := itemRepo.QueryItems(ctx, repository.ItemFilter{
			UserID:     user.ID,
			SearchTerm: payload,
			SortBy:     payload,
			SortOrder:  payload,
			Recursive:  true,
		})
		if qErr != nil {
			t.Fatalf("QueryItems errored on SQLi payload %q: %v", payload, qErr)
		}
		if tot != 0 || len(res) != 0 {
			t.Fatalf("expected 0 matches for SQLi payload %q, got %d", payload, tot)
		}
	}
	// Verify media_items table intact
	if _, _, err := itemRepo.QueryItems(ctx, repository.ItemFilter{UserID: user.ID, Recursive: true}); err != nil {
		t.Fatalf("table damaged after SQLi test: %v", err)
	}

	// IsResume / IsPlayed / IsFavorite combinations
	now := time.Now().UTC()
	// mov1: in progress (position > 0, played = false) + favorite
	if err := stateRepo.UpdatePosition(ctx, user.ID, mov1.ID, 5000, now); err != nil {
		t.Fatal(err)
	}
	if err := stateRepo.SetFavorite(ctx, user.ID, mov1.ID, true); err != nil {
		t.Fatal(err)
	}
	// mov2: played = true, favorite = true
	if err := stateRepo.SetPlayed(ctx, user.ID, mov2.ID, true, now); err != nil {
		t.Fatal(err)
	}
	if err := stateRepo.SetFavorite(ctx, user.ID, mov2.ID, true); err != nil {
		t.Fatal(err)
	}

	bTrue, bFalse := true, false
	// IsResume=true, IsPlayed=false, IsFavorite=true -> mov1
	res, tot, err := itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID: user.ID, IsResume: &bTrue, IsPlayed: &bFalse, IsFavorite: &bTrue, Recursive: true,
	})
	if err != nil || tot != 1 || res[0].ID != mov1.ID {
		t.Fatalf("expected mov1 for resume+unplayed+favorite, got tot=%d res=%+v err=%v", tot, res, err)
	}

	// IsResume=true, IsPlayed=true -> contradictory, 0 items
	res, tot, err = itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID: user.ID, IsResume: &bTrue, IsPlayed: &bTrue, Recursive: true,
	})
	if err != nil || tot != 0 || len(res) != 0 {
		t.Fatalf("expected 0 for resume+played, got tot=%d err=%v", tot, err)
	}

	// IsResume=false, IsPlayed=true, IsFavorite=true -> mov2
	res, tot, err = itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID: user.ID, IsResume: &bFalse, IsPlayed: &bTrue, IsFavorite: &bTrue, Recursive: true,
	})
	if err != nil || tot != 1 || res[0].ID != mov2.ID {
		t.Fatalf("expected mov2 for !resume+played+favorite, got tot=%d res=%+v err=%v", tot, res, err)
	}

	// NextUp across multi-season show
	series, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, MediaType: domain.MediaTypeSeries, Title: "Multi Season Show", FilePath: "/l2/show",
	})
	if err != nil {
		t.Fatal(err)
	}
	s1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &series.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeSeason, Title: "Season 1", SeasonNumber: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &series.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeSeason, Title: "Season 2", SeasonNumber: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	s1e1, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &s1.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeEpisode, Title: "S1E1", SeasonNumber: 1, EpisodeNumber: 1, FilePath: "/l2/show/s1e1.mkv",
	})
	s1e2, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &s1.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeEpisode, Title: "S1E2", SeasonNumber: 1, EpisodeNumber: 2, FilePath: "/l2/show/s1e2.mkv",
	})
	s2e1, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &s2.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeEpisode, Title: "S2E1", SeasonNumber: 2, EpisodeNumber: 1, FilePath: "/l2/show/s2e1.mkv",
	})
	s2e2, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: lib2.ID, ParentID: &s2.ID, SeriesID: &series.ID, MediaType: domain.MediaTypeEpisode, Title: "S2E2", SeasonNumber: 2, EpisodeNumber: 2, FilePath: "/l2/show/s2e2.mkv",
	})

	// 1. Watch S1E1, S1E2 -> NextUp must cross season boundary to S2E1
	_ = stateRepo.SetPlayed(ctx, user.ID, s1e1.ID, true, now)
	_ = stateRepo.SetPlayed(ctx, user.ID, s1e2.ID, true, now.Add(time.Second))

	next, err := itemRepo.GetNextUp(ctx, user.ID, nil, false, nil, 10)
	if err != nil || len(next) != 1 || next[0].ID != s2e1.ID {
		t.Fatalf("expected S2E1 next up across season boundary, got %+v err=%v", next, err)
	}

	// 2. ACL restricted to lib1 -> NextUp for lib2 show must be empty
	nextDenied, err := itemRepo.GetNextUp(ctx, user.ID, []int64{lib1.ID}, true, &series.ID, 10)
	if err != nil || len(nextDenied) != 0 {
		t.Fatalf("expected empty NextUp when series library denied by ACL, got %+v err=%v", nextDenied, err)
	}

	// 3. Watch S2E1 and S2E2 -> NextUp must be empty (series completed)
	_ = stateRepo.SetPlayed(ctx, user.ID, s2e1.ID, true, now.Add(2*time.Second))
	_ = stateRepo.SetPlayed(ctx, user.ID, s2e2.ID, true, now.Add(3*time.Second))
	nextDone, err := itemRepo.GetNextUp(ctx, user.ID, nil, false, nil, 10)
	if err != nil || len(nextDone) != 0 {
		t.Fatalf("expected 0 NextUp after watching all episodes, got %+v err=%v", nextDone, err)
	}
}

func TestChallengerShard2_MediaService_IdleReapKeepsActiveSession(t *testing.T) {
	ctx := context.Background()
	vidDir := t.TempDir()
	vidPath := filepath.Join(vidDir, "reap.mkv")
	createTestVideo(t, vidPath, 4)

	itemRepo := &mockEMediaItemRepo{
		items: map[int64]*domain.MediaItem{
			1: {
				ID: 1, UUID: domain.NewUUID(), LibraryID: 1, MediaType: domain.MediaTypeMovie,
				Title: "Reap Test", FilePath: vidPath, Container: "mkv", VideoCodec: "h264", AudioCodec: "aac",
				Width: 320, Height: 180, RuntimeTicks: 40000000,
			},
		},
	}
	streamRepo := &mockEMediaStreamRepo{streams: map[int64][]domain.MediaStream{}}
	userRepo := &mockEUserRepo{access: map[int64][]int64{}}
	cfg := &config.Config{
		CacheDir: t.TempDir(),
		Transcoding: config.TranscodingConfig{
			HWAccel:            "none",
			DefaultPreset:      "ultrafast",
			IdleTimeoutMinutes: 10,
		},
	}
	cfg.ApplyDefaults()

	mediaSvc := services.NewMediaService(itemRepo, streamRepo, userRepo, nil, cfg)
	defer mediaSvc.StopAllSessions()

	admin := &domain.User{
		ID: 1, Username: "admin", Role: domain.RoleAdmin, IsApproved: true, Permissions: domain.DefaultUserPermissions(),
	}

	s1, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{ItemID: 1, PlayMethod: "Transcode", Preset: "ultrafast"})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := mediaSvc.GetPlaybackInfo(ctx, admin, services.PlaybackRequest{ItemID: 1, PlayMethod: "Transcode", Preset: "ultrafast"})
	if err != nil {
		t.Fatal(err)
	}

	seg1, err := mediaSvc.GetStreamFile(s1.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir1 := filepath.Dir(seg1)

	seg2, err := mediaSvc.GetStreamFile(s2.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir2 := filepath.Dir(seg2)

	// Wait 300ms, then touch s2 via GetMasterPlaylist so only s1 is stale relative to 200ms maxIdle
	time.Sleep(300 * time.Millisecond)
	if _, err := mediaSvc.GetMasterPlaylist(s2.SessionID, ""); err != nil {
		t.Fatal(err)
	}

	type idleReaper interface {
		ReapIdleSessions(maxIdle time.Duration) int
	}
	reaped := mediaSvc.(idleReaper).ReapIdleSessions(200 * time.Millisecond)
	if reaped != 1 {
		t.Fatalf("expected 1 stale session reaped, got %d", reaped)
	}
	if _, err := os.Stat(dir1); !os.IsNotExist(err) {
		t.Fatalf("expected reaped session dir1 %s to be deleted, err=%v", dir1, err)
	}
	if _, err := os.Stat(dir2); err != nil {
		t.Fatalf("expected active session dir2 %s to remain, err=%v", dir2, err)
	}
	if len(mediaSvc.GetAllSessions()) != 1 || mediaSvc.GetAllSessions()[0].SessionID != s2.SessionID {
		t.Fatalf("expected only s2 to remain active: %+v", mediaSvc.GetAllSessions())
	}
}
