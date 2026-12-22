package sqlite

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

func TestInitDB_Pragmas(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode failed: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", journalMode)
	}

	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys failed: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}
}

func TestUserAndLibraryRepositories(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	userRepo := NewUserRepository(db)
	libRepo := NewLibraryRepository(db)

	perms := domain.DefaultUserPermissions()
	perms.MaxBitrate = 20_000_000
	admin, err := userRepo.Create(ctx, &domain.User{
		Username:     "admin",
		Email:        "Admin@Example.com",
		DisplayName:  "Administrator",
		PasswordHash: []byte("hash1"),
		Role:         domain.RoleAdmin,
		IsApproved:   true,
		Permissions:  perms,
	})
	if err != nil {
		t.Fatalf("Create admin failed: %v", err)
	}
	if len(admin.UUID) != 32 {
		t.Fatalf("expected 32-char UUID, got %q", admin.UUID)
	}

	userPerms := domain.DefaultUserPermissions()
	userPerms.AllLibraries = false
	regular, err := userRepo.Create(ctx, &domain.User{
		Username:     "alice",
		Email:        "alice@example.com",
		PasswordHash: []byte("hash2"),
		Role:         domain.RoleUser,
		IsApproved:   false,
		Permissions:  userPerms,
	})
	if err != nil {
		t.Fatalf("Create regular failed: %v", err)
	}

	cnt, err := userRepo.Count(ctx)
	if err != nil || cnt != 2 {
		t.Fatalf("expected count=2, got %d, err=%v", cnt, err)
	}

	gotAdmin, err := userRepo.GetAdmin(ctx)
	if err != nil || gotAdmin.ID != admin.ID {
		t.Fatalf("GetAdmin mismatch: got %+v, err=%v", gotAdmin, err)
	}

	gotByEmail, err := userRepo.GetByEmail(ctx, "admin@example.com")
	if err != nil || gotByEmail.ID != admin.ID {
		t.Fatalf("GetByEmail case-insensitive lookup failed: got %+v, err=%v", gotByEmail, err)
	}

	gotByUUID, err := userRepo.GetByUUID(ctx, regular.UUID)
	if err != nil || gotByUUID.Username != "alice" || gotByUUID.IsApproved {
		t.Fatalf("GetByUUID mismatch: %+v, err=%v", gotByUUID, err)
	}

	regular.IsApproved = true
	regular.DisplayName = "Alice"
	if err := userRepo.Update(ctx, regular); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if err := userRepo.UpdatePassword(ctx, regular.ID, []byte("newhash")); err != nil {
		t.Fatalf("UpdatePassword failed: %v", err)
	}
	loginAt := time.Now().UTC().Truncate(time.Second)
	if err := userRepo.UpdateLastLogin(ctx, regular.ID, loginAt); err != nil {
		t.Fatalf("UpdateLastLogin failed: %v", err)
	}

	updated, _ := userRepo.GetByID(ctx, regular.ID)
	if !updated.IsApproved || string(updated.PasswordHash) != "newhash" || updated.LastLoginAt == nil || !updated.LastLoginAt.Equal(loginAt) {
		t.Fatalf("updated user fields mismatch: %+v", updated)
	}

	if _, err := userRepo.GetByID(ctx, 99999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing user, got %v", err)
	}

	// Libraries & ACLs
	lib1, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name:        "Movies",
		DevicePath:  "/media/movies",
		MediaType:   domain.LibraryTypeMovies,
		OwnerID:     admin.ID,
		ScanEnabled: true,
	})
	if err != nil {
		t.Fatalf("Create lib1 failed: %v", err)
	}
	lib2, err := libRepo.Create(ctx, &domain.MediaLibrary{
		Name:        "Shows",
		DevicePath:  "/media/shows",
		MediaType:   domain.LibraryTypeSeries,
		OwnerID:     admin.ID,
		ScanEnabled: true,
	})
	if err != nil {
		t.Fatalf("Create lib2 failed: %v", err)
	}

	if err := userRepo.SetLibraryAccess(ctx, regular.ID, []int64{lib2.ID}); err != nil {
		t.Fatalf("SetLibraryAccess failed: %v", err)
	}
	access, err := userRepo.GetLibraryAccess(ctx, regular.ID)
	if err != nil || len(access) != 1 || access[0] != lib2.ID {
		t.Fatalf("GetLibraryAccess mismatch: %v, err=%v", access, err)
	}

	accessibleRestricted, err := libRepo.GetAccessibleByUser(ctx, regular.ID, false)
	if err != nil || len(accessibleRestricted) != 1 || accessibleRestricted[0].ID != lib2.ID {
		t.Fatalf("GetAccessibleByUser(false) mismatch: %+v, err=%v", accessibleRestricted, err)
	}
	accessibleAll, err := libRepo.GetAccessibleByUser(ctx, regular.ID, true)
	if err != nil || len(accessibleAll) != 2 {
		t.Fatalf("GetAccessibleByUser(true) mismatch: %+v, err=%v", accessibleAll, err)
	}

	lib1.Name = "4K Movies"
	if err := libRepo.Update(ctx, lib1); err != nil {
		t.Fatalf("Update library failed: %v", err)
	}
	scanAt := time.Now().UTC().Truncate(time.Second)
	if err := libRepo.UpdateLastScanned(ctx, lib1.ID, scanAt); err != nil {
		t.Fatalf("UpdateLastScanned failed: %v", err)
	}
	gotLib, err := libRepo.GetByUUID(ctx, lib1.UUID)
	if err != nil || gotLib.Name != "4K Movies" || gotLib.LastScannedAt == nil || !gotLib.LastScannedAt.Equal(scanAt) {
		t.Fatalf("GetByUUID library mismatch: %+v, err=%v", gotLib, err)
	}

	if err := libRepo.Delete(ctx, lib1.ID); err != nil {
		t.Fatalf("Delete library failed: %v", err)
	}
	if _, err := libRepo.GetByID(ctx, lib1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for deleted library, got %v", err)
	}
}

func TestOAuthInviteAndAppPasswordRepositories(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	userRepo := NewUserRepository(db)
	oauthRepo := NewOAuthRepository(db)
	inviteRepo := NewInviteRepository(db)
	appPassRepo := NewAppPasswordRepository(db)

	u, err := userRepo.Create(ctx, &domain.User{
		Username:   "bob",
		Role:       domain.RoleUser,
		IsApproved: true,
	})
	if err != nil {
		t.Fatalf("Create user failed: %v", err)
	}

	// OAuth
	ident, err := oauthRepo.Create(ctx, &domain.OAuthIdentity{
		UserID:         u.ID,
		Provider:       "github",
		ProviderUserID: "gh-123",
		Email:          "bob@github.com",
		DisplayName:    "Bob",
	})
	if err != nil {
		t.Fatalf("OAuth Create failed: %v", err)
	}
	gotIdent, err := oauthRepo.GetByProviderUser(ctx, "github", "gh-123")
	if err != nil || gotIdent.ID != ident.ID {
		t.Fatalf("GetByProviderUser failed: %+v, err=%v", gotIdent, err)
	}
	listIdent, err := oauthRepo.GetByUserID(ctx, u.ID)
	if err != nil || len(listIdent) != 1 {
		t.Fatalf("GetByUserID failed: %+v, err=%v", listIdent, err)
	}
	if err := oauthRepo.DeleteByUserAndProvider(ctx, u.ID, "github"); err != nil {
		t.Fatalf("DeleteByUserAndProvider failed: %v", err)
	}
	if _, err := oauthRepo.GetByProviderUser(ctx, "github", "gh-123"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after OAuth delete, got %v", err)
	}

	// Invites & atomic IncrementUseCount
	inv, err := inviteRepo.Create(ctx, &domain.Invite{
		Token:       "tok-limited",
		Email:       "friend@example.com",
		CreatedBy:   u.ID,
		Role:        domain.RoleUser,
		Permissions: domain.DefaultUserPermissions(),
		LibraryIDs:  []int64{1, 2},
		MaxUses:     2,
	})
	if err != nil {
		t.Fatalf("Invite Create failed: %v", err)
	}
	gotInv, err := inviteRepo.GetByToken(ctx, "tok-limited")
	if err != nil || len(gotInv.LibraryIDs) != 2 {
		t.Fatalf("GetByToken failed: %+v, err=%v", gotInv, err)
	}

	// Concurrent use attempts: 5 goroutines race for 2 slots
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	expired := 0
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := inviteRepo.IncrementUseCount(ctx, inv.ID)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, domain.ErrInviteExpired) {
				expired++
			} else {
				t.Errorf("unexpected error in IncrementUseCount: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 2 || expired != 3 {
		t.Fatalf("expected 2 successes and 3 ErrInviteExpired, got %d successes, %d expired", successes, expired)
	}

	// Unlimited max_uses (<= 0)
	unlim, err := inviteRepo.Create(ctx, &domain.Invite{
		Token:     "tok-unlimited",
		CreatedBy: u.ID,
		Role:      domain.RoleUser,
		MaxUses:   0,
	})
	if err != nil {
		t.Fatalf("Create unlimited invite failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := inviteRepo.IncrementUseCount(ctx, unlim.ID); err != nil {
			t.Fatalf("unlimited invite failed on use %d: %v", i, err)
		}
	}
	if allInv, err := inviteRepo.GetAll(ctx); err != nil || len(allInv) != 2 {
		t.Fatalf("GetAll invites failed: len=%d, err=%v", len(allInv), err)
	}
	if err := inviteRepo.Delete(ctx, unlim.ID); err != nil {
		t.Fatalf("Delete invite failed: %v", err)
	}

	// App Passwords
	ap1, err := appPassRepo.Create(ctx, &domain.JellyfinAppPassword{
		UserID:       u.ID,
		Name:         "Kodi",
		PasswordHash: []byte("hashA"),
	})
	if err != nil {
		t.Fatalf("AppPassword Create failed: %v", err)
	}
	ap2, err := appPassRepo.Create(ctx, &domain.JellyfinAppPassword{
		UserID:       u.ID,
		Name:         "Swiftfin",
		PasswordHash: []byte("hashB"),
	})
	if err != nil {
		t.Fatalf("AppPassword Create 2 failed: %v", err)
	}

	if err := appPassRepo.UpdateLastUsed(ctx, ap1.ID, time.Now().UTC()); err != nil {
		t.Fatalf("UpdateLastUsed failed: %v", err)
	}
	if err := appPassRepo.Revoke(ctx, ap2.ID, time.Now().UTC()); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}

	allAP, err := appPassRepo.GetByUserID(ctx, u.ID)
	if err != nil || len(allAP) != 2 {
		t.Fatalf("GetByUserID expected 2, got %d, err=%v", len(allAP), err)
	}
	activeAP, err := appPassRepo.GetActiveByUserID(ctx, u.ID)
	if err != nil || len(activeAP) != 1 || activeAP[0].ID != ap1.ID {
		t.Fatalf("GetActiveByUserID expected [ap1], got %+v, err=%v", activeAP, err)
	}
}

func TestMediaItemRepository_HierarchyPruneQueryAndNextUp(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	userRepo := NewUserRepository(db)
	libRepo := NewLibraryRepository(db)
	itemRepo := NewMediaItemRepository(db)
	streamRepo := NewMediaStreamRepository(db)
	artRepo := NewArtworkRepository(db)
	stateRepo := NewUserMediaStateRepository(db)

	admin, _ := userRepo.Create(ctx, &domain.User{Username: "admin", Role: domain.RoleAdmin, IsApproved: true})
	movieLib, _ := libRepo.Create(ctx, &domain.MediaLibrary{Name: "Movies", DevicePath: "/movies", MediaType: domain.LibraryTypeMovies, OwnerID: admin.ID})
	tvLib, _ := libRepo.Create(ctx, &domain.MediaLibrary{Name: "TV", DevicePath: "/tv", MediaType: domain.LibraryTypeSeries, OwnerID: admin.ID})

	now := time.Now().UTC().Truncate(time.Second)

	// Movies
	m1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:       movieLib.ID,
		MediaType:       domain.MediaTypeMovie,
		Title:           "Alien",
		SortTitle:       "alien",
		Year:            1979,
		PremiereDate:    "1979-05-25",
		CommunityRating: 8.5,
		RuntimeTicks:    70_000_000_000,
		FilePath:        "/movies/Alien (1979)/Alien.mkv",
		Genres:          []string{"Sci-Fi", "Horror"},
		Studios:         []string{"20th Century Fox"},
		People:          []domain.Person{{Name: "Sigourney Weaver", Role: "Ripley", Type: "Actor"}},
		AddedAt:         now.Add(-2 * time.Hour),
		UpdatedAt:       now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Upsert m1 failed: %v", err)
	}
	// Upsert same file_path preserves UUID
	m1Updated, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:       movieLib.ID,
		MediaType:       domain.MediaTypeMovie,
		Title:           "Alien (Director's Cut)",
		SortTitle:       "alien",
		Year:            1979,
		CommunityRating: 8.6,
		FilePath:        "/movies/Alien (1979)/Alien.mkv",
		Genres:          []string{"Sci-Fi", "Horror"},
	})
	if err != nil {
		t.Fatalf("Upsert m1 update failed: %v", err)
	}
	if m1Updated.ID != m1.ID || m1Updated.UUID != m1.UUID || m1Updated.Title != "Alien (Director's Cut)" {
		t.Fatalf("Upsert on existing file_path should preserve ID/UUID and update fields: old=%+v new=%+v", m1, m1Updated)
	}

	m2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:       movieLib.ID,
		MediaType:       domain.MediaTypeMovie,
		Title:           "Blade Runner",
		SortTitle:       "blade runner",
		Year:            1982,
		PremiereDate:    "1982-06-25",
		CommunityRating: 8.1,
		FilePath:        "/movies/Blade Runner.mkv",
		Genres:          []string{"Sci-Fi", "Drama"},
		AddedAt:         now.Add(-1 * time.Hour),
		UpdatedAt:       now.Add(-1 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Upsert m2 failed: %v", err)
	}

	// Series -> Seasons -> Episodes (including Season 0 and multiple shows with file_path = NULL on seasons)
	show1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: movieLib.ID, // intentionally wrong? No, put in tvLib
		MediaType: domain.MediaTypeSeries,
		Title:     "Severance",
		SortTitle: "severance",
		FilePath:  "/tv/Severance",
		Genres:    []string{"Thriller", "Sci-Fi"},
	})
	if err != nil {
		t.Fatalf("Upsert show1 temp failed: %v", err)
	}
	show1.LibraryID = tvLib.ID
	if err := itemRepo.Update(ctx, show1); err != nil {
		t.Fatalf("Update show1 library failed: %v", err)
	}

	show2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID: tvLib.ID,
		MediaType: domain.MediaTypeSeries,
		Title:     "Andor",
		SortTitle: "andor",
		FilePath:  "/tv/Andor",
		Genres:    []string{"Action"},
	})
	if err != nil {
		t.Fatalf("Upsert show2 failed: %v", err)
	}

	// Two seasons across two different shows both have file_path = NULL (and even Season 0!)
	s1show1, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:    tvLib.ID,
		ParentID:     &show1.ID,
		SeriesID:     &show1.ID,
		MediaType:    domain.MediaTypeSeason,
		Title:        "Season 1",
		SeasonNumber: 1,
		FilePath:     "/should-be-ignored-for-season",
	})
	if err != nil {
		t.Fatalf("Upsert s1show1 failed: %v", err)
	}
	if s1show1.FilePath != "" {
		t.Fatalf("season file_path must be NULL/empty, got %q", s1show1.FilePath)
	}
	// Re-upsert same season must update in place without duplicates
	s1show1Dup, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:    tvLib.ID,
		ParentID:     &show1.ID,
		SeriesID:     &show1.ID,
		MediaType:    domain.MediaTypeSeason,
		Title:        "Season 1 Updated",
		SeasonNumber: 1,
	})
	if err != nil || s1show1Dup.ID != s1show1.ID || s1show1Dup.UUID != s1show1.UUID {
		t.Fatalf("season upsert should update in place: old=%+v new=%+v err=%v", s1show1, s1show1Dup, err)
	}

	s0show2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:    tvLib.ID,
		ParentID:     &show2.ID,
		SeriesID:     &show2.ID,
		MediaType:    domain.MediaTypeSeason,
		Title:        "Specials",
		SeasonNumber: 0,
	})
	if err != nil {
		t.Fatalf("Upsert s0show2 failed: %v", err)
	}
	foundS0, err := itemRepo.FindSeason(ctx, show2.ID, 0)
	if err != nil || foundS0.ID != s0show2.ID {
		t.Fatalf("FindSeason(0) failed: %+v, err=%v", foundS0, err)
	}

	s1show2, err := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:    tvLib.ID,
		ParentID:     &show2.ID,
		SeriesID:     &show2.ID,
		MediaType:    domain.MediaTypeSeason,
		Title:        "Season 1",
		SeasonNumber: 1,
	})
	if err != nil {
		t.Fatalf("Upsert s1show2 failed: %v", err)
	}

	ep1, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:     tvLib.ID,
		ParentID:      &s1show1.ID,
		SeriesID:      &show1.ID,
		MediaType:     domain.MediaTypeEpisode,
		Title:         "Good News About Hell",
		SeasonNumber:  1,
		EpisodeNumber: 1,
		FilePath:      "/tv/Severance/S01E01.mkv",
	})
	ep2, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:     tvLib.ID,
		ParentID:      &s1show1.ID,
		SeriesID:      &show1.ID,
		MediaType:     domain.MediaTypeEpisode,
		Title:         "Half Loop",
		SeasonNumber:  1,
		EpisodeNumber: 2,
		FilePath:      "/tv/Severance/S01E02.mkv",
	})
	ep3, _ := itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:     tvLib.ID,
		ParentID:      &s1show1.ID,
		SeriesID:      &show1.ID,
		MediaType:     domain.MediaTypeEpisode,
		Title:         "In Perpetuity",
		SeasonNumber:  1,
		EpisodeNumber: 3,
		FilePath:      "/tv/Severance/S01E03.mkv",
	})
	_, _ = itemRepo.Upsert(ctx, &domain.MediaItem{
		LibraryID:     tvLib.ID,
		ParentID:      &s1show2.ID,
		SeriesID:      &show2.ID,
		MediaType:     domain.MediaTypeEpisode,
		Title:         "Kassa",
		SeasonNumber:  1,
		EpisodeNumber: 1,
		FilePath:      "/tv/Andor/S01E01.mkv",
	})

	// Streams & Artwork
	if err := streamRepo.ReplaceForItem(ctx, m1.ID, []domain.MediaStream{
		{StreamIndex: 0, StreamType: domain.StreamTypeVideo, Codec: "h264", Width: 1920, Height: 1080, IsDefault: true},
		{StreamIndex: 1, StreamType: domain.StreamTypeAudio, Codec: "aac", Language: "eng", Channels: 2, IsDefault: true},
	}); err != nil {
		t.Fatalf("ReplaceForItem failed: %v", err)
	}
	streams, err := streamRepo.GetByItemID(ctx, m1.ID)
	if err != nil || len(streams) != 2 {
		t.Fatalf("GetByItemID streams mismatch: %+v, err=%v", streams, err)
	}
	if s, err := streamRepo.GetByItemAndIndex(ctx, m1.ID, 1); err != nil || s.Codec != "aac" {
		t.Fatalf("GetByItemAndIndex mismatch: %+v, err=%v", s, err)
	}

	if _, err := artRepo.Upsert(ctx, &domain.Artwork{ItemID: m1.ID, ArtworkType: domain.ArtworkTypePrimary, LocalPath: "/cache/alien.jpg", Tag: "tag1"}); err != nil {
		t.Fatalf("Artwork Upsert failed: %v", err)
	}
	if _, err := artRepo.Upsert(ctx, &domain.Artwork{ItemID: m1.ID, ArtworkType: domain.ArtworkTypePrimary, LocalPath: "/cache/alien2.jpg", Tag: "tag2"}); err != nil {
		t.Fatalf("Artwork Upsert update failed: %v", err)
	}
	gotArt, err := artRepo.GetByItemAndType(ctx, m1.ID, domain.ArtworkTypePrimary)
	if err != nil || gotArt.Tag != "tag2" {
		t.Fatalf("Artwork mismatch: %+v, err=%v", gotArt, err)
	}

	// UserMediaState + Empty slice guard
	emptyStates, err := stateRepo.GetByUserAndItemIDs(ctx, admin.ID, nil)
	if err != nil || len(emptyStates) != 0 {
		t.Fatalf("GetByUserAndItemIDs empty slice guard failed: %v, err=%v", emptyStates, err)
	}
	_ = stateRepo.SetPlayed(ctx, admin.ID, ep1.ID, true, now.Add(-10*time.Minute))
	_ = stateRepo.UpdatePosition(ctx, admin.ID, m1.ID, 500_000, now.Add(-5*time.Minute))
	_ = stateRepo.SetFavorite(ctx, admin.ID, m2.ID, true)

	stateMap, err := stateRepo.GetByUserAndItemIDs(ctx, admin.ID, []int64{ep1.ID, m1.ID, m2.ID})
	if err != nil || len(stateMap) != 3 || !stateMap[ep1.ID].Played || !stateMap[m2.ID].IsFavorite || stateMap[m1.ID].PositionTicks != 500_000 {
		t.Fatalf("GetByUserAndItemIDs mismatch: %+v, err=%v", stateMap, err)
	}

	// QueryItems tests
	// 1. ACL enforcement with empty libraries -> 0
	aclEmpty, aclTotal, err := itemRepo.QueryItems(ctx, repository.ItemFilter{EnforceLibraryACL: true, LibraryIDs: []int64{}})
	if err != nil || aclTotal != 0 || len(aclEmpty) != 0 {
		t.Fatalf("expected empty ACL result, got len=%d total=%d err=%v", len(aclEmpty), aclTotal, err)
	}

	// 2. Top-level non-recursive in TV library returns only series (not seasons/episodes)
	tvTop, tvTotal, err := itemRepo.QueryItems(ctx, repository.ItemFilter{LibraryID: &tvLib.ID, Recursive: false})
	if err != nil || tvTotal != 2 || len(tvTop) != 2 {
		t.Fatalf("expected 2 series at TV root, got len=%d total=%d err=%v", len(tvTop), tvTotal, err)
	}

	// 3. Genre filter + sort by rating desc + hydration
	scifi, scifiTotal, err := itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID:     admin.ID,
		MediaTypes: []string{domain.MediaTypeMovie},
		Genres:     []string{"sci-fi"},
		SortBy:     "rating",
		SortOrder:  "desc",
	})
	if err != nil || scifiTotal != 2 || len(scifi) != 2 || scifi[0].ID != m1.ID {
		t.Fatalf("genre/rating query mismatch: total=%d items=%+v err=%v", scifiTotal, scifi, err)
	}
	if scifi[0].UserState == nil || scifi[0].UserState.PositionTicks != 500_000 || len(scifi[0].Artwork) != 1 {
		t.Fatalf("expected hydrated UserState and Artwork on m1, got %+v", scifi[0])
	}

	// 4. Resume filter
	isResume := true
	resumes, resTotal, err := itemRepo.QueryItems(ctx, repository.ItemFilter{UserID: admin.ID, IsResume: &isResume, Recursive: true})
	if err != nil || resTotal != 1 || resumes[0].ID != m1.ID {
		t.Fatalf("resume query mismatch: total=%d items=%+v err=%v", resTotal, resumes, err)
	}

	// 5. SearchTerm + pagination
	epQuery, epTotal, err := itemRepo.QueryItems(ctx, repository.ItemFilter{
		UserID:     admin.ID,
		SeriesID:   &show1.ID,
		MediaTypes: []string{domain.MediaTypeEpisode},
		SortBy:     "episode",
		SortOrder:  "asc",
		Offset:     1,
		Limit:      1,
	})
	if err != nil || epTotal != 3 || len(epQuery) != 1 || epQuery[0].ID != ep2.ID {
		t.Fatalf("episode pagination mismatch: total=%d items=%+v err=%v", epTotal, epQuery, err)
	}
	if epQuery[0].SeriesName != "Severance" || epQuery[0].SeriesUUID != show1.UUID || epQuery[0].SeasonUUID != s1show1.UUID {
		t.Fatalf("episode relation hydration mismatch: %+v", epQuery[0])
	}

	// 6. GetNextUp
	nextUp, err := itemRepo.GetNextUp(ctx, admin.ID, []int64{tvLib.ID}, true, nil, 10)
	if err != nil || len(nextUp) != 1 || nextUp[0].ID != ep2.ID {
		t.Fatalf("GetNextUp expected ep2, got %+v, err=%v", nextUp, err)
	}
	// Mark ep2 played -> NextUp becomes ep3
	_ = stateRepo.SetPlayed(ctx, admin.ID, ep2.ID, true, now)
	nextUpSpecific, err := itemRepo.GetNextUp(ctx, admin.ID, []int64{tvLib.ID}, true, &show1.ID, 10)
	if err != nil || len(nextUpSpecific) != 1 || nextUpSpecific[0].ID != ep3.ID {
		t.Fatalf("GetNextUp specific series expected ep3, got %+v, err=%v", nextUpSpecific, err)
	}

	// 7. GetGenres
	genres, err := itemRepo.GetGenres(ctx, []int64{movieLib.ID}, true, nil)
	if err != nil || len(genres) != 3 {
		t.Fatalf("GetGenres movieLib expected 3 (Drama, Horror, Sci-Fi), got %v, err=%v", genres, err)
	}

	// 8. DeleteByFilePathNotIn & DeleteEmptyContainers
	// Keep only Severance ep1; ep2, ep3, and Andor S01E01 should be deleted.
	// Series/season rows must NOT be deleted by DeleteByFilePathNotIn.
	deletedFiles, err := itemRepo.DeleteByFilePathNotIn(ctx, tvLib.ID, []string{ep1.FilePath})
	if err != nil || deletedFiles != 3 {
		t.Fatalf("DeleteByFilePathNotIn expected 3 deleted episodes, got %d, err=%v", deletedFiles, err)
	}
	if _, err := itemRepo.GetByID(ctx, show2.ID); err != nil {
		t.Fatalf("series show2 must NOT be deleted by DeleteByFilePathNotIn: %v", err)
	}

	// Now show2 has empty Season 0 and empty Season 1 (0 episodes) -> DeleteEmptyContainers
	// must prune s0show2, s1show2, and show2 (3 containers), while keeping s1show1 and show1 (because ep1 remains).
	pruned, err := itemRepo.DeleteEmptyContainers(ctx, tvLib.ID)
	if err != nil || pruned != 3 {
		t.Fatalf("DeleteEmptyContainers expected 3 pruned containers, got %d, err=%v", pruned, err)
	}
	if _, err := itemRepo.GetByID(ctx, show1.ID); err != nil {
		t.Fatalf("show1 should remain after pruning: %v", err)
	}
	if _, err := itemRepo.GetByID(ctx, show2.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("show2 should be pruned, got err=%v", err)
	}

	// Empty paths slice -> deletes all movies in movieLib via DeleteMediaItemsByLibraryTypes
	deletedMovies, err := itemRepo.DeleteByFilePathNotIn(ctx, movieLib.ID, []string{})
	if err != nil || deletedMovies != 2 {
		t.Fatalf("DeleteByFilePathNotIn([]) expected 2 deleted movies, got %d, err=%v", deletedMovies, err)
	}
}

func TestCollectionPlaylistActivityAndDisplayPrefRepositories(t *testing.T) {
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	userRepo := NewUserRepository(db)
	libRepo := NewLibraryRepository(db)
	itemRepo := NewMediaItemRepository(db)
	colRepo := NewCollectionRepository(db)
	plRepo := NewPlaylistRepository(db)
	actRepo := NewActivityRepository(db)
	prefRepo := NewDisplayPreferenceRepository(db)

	u, _ := userRepo.Create(ctx, &domain.User{Username: "carol", Role: domain.RoleUser, IsApproved: true})
	lib, _ := libRepo.Create(ctx, &domain.MediaLibrary{Name: "Movies", DevicePath: "/m", MediaType: domain.LibraryTypeMovies, OwnerID: u.ID})
	m1, _ := itemRepo.Upsert(ctx, &domain.MediaItem{LibraryID: lib.ID, MediaType: domain.MediaTypeMovie, Title: "Movie 1", FilePath: "/m/1.mkv"})
	m2, _ := itemRepo.Upsert(ctx, &domain.MediaItem{LibraryID: lib.ID, MediaType: domain.MediaTypeMovie, Title: "Movie 2", FilePath: "/m/2.mkv"})

	// Collections + empty slice guards
	col, err := colRepo.Create(ctx, &domain.Collection{Name: "Favorites", Overview: "Best", CreatedBy: u.ID})
	if err != nil {
		t.Fatalf("Create collection failed: %v", err)
	}
	if err := colRepo.AddItems(ctx, col.ID, nil); err != nil {
		t.Fatalf("AddItems empty failed: %v", err)
	}
	if err := colRepo.RemoveItems(ctx, col.ID, nil); err != nil {
		t.Fatalf("RemoveItems empty failed: %v", err)
	}
	if err := colRepo.AddItems(ctx, col.ID, []int64{m1.ID, m2.ID}); err != nil {
		t.Fatalf("AddItems failed: %v", err)
	}
	colItems, err := colRepo.GetItems(ctx, col.ID)
	if err != nil || len(colItems) != 2 || colItems[0].ID != m1.ID {
		t.Fatalf("GetItems collection mismatch: %+v, err=%v", colItems, err)
	}
	if err := colRepo.RemoveItems(ctx, col.ID, []int64{m1.ID}); err != nil {
		t.Fatalf("RemoveItems failed: %v", err)
	}
	colItems, _ = colRepo.GetItems(ctx, col.ID)
	if len(colItems) != 1 || colItems[0].ID != m2.ID {
		t.Fatalf("expected [m2], got %+v", colItems)
	}

	// Playlists + empty slice guards
	pl, err := plRepo.Create(ctx, &domain.Playlist{Name: "Weekend", OwnerID: u.ID, MediaType: "video"})
	if err != nil {
		t.Fatalf("Create playlist failed: %v", err)
	}
	if err := plRepo.AddItems(ctx, pl.ID, nil); err != nil {
		t.Fatalf("Playlist AddItems empty failed: %v", err)
	}
	if err := plRepo.RemoveItems(ctx, pl.ID, nil); err != nil {
		t.Fatalf("Playlist RemoveItems empty failed: %v", err)
	}
	if err := plRepo.AddItems(ctx, pl.ID, []int64{m2.ID, m1.ID}); err != nil {
		t.Fatalf("Playlist AddItems failed: %v", err)
	}
	plItems, err := plRepo.GetItems(ctx, pl.ID)
	if err != nil || len(plItems) != 2 || plItems[0].ID != m2.ID {
		t.Fatalf("Playlist GetItems mismatch: %+v, err=%v", plItems, err)
	}
	if err := plRepo.RemoveItems(ctx, pl.ID, []int64{m2.ID}); err != nil {
		t.Fatalf("Playlist RemoveItems failed: %v", err)
	}
	plItems, _ = plRepo.GetItems(ctx, pl.ID)
	if len(plItems) != 1 || plItems[0].ID != m1.ID {
		t.Fatalf("Playlist expected [m1], got %+v", plItems)
	}

	// Activity & Playback History / Stats
	now := time.Now().UTC().Truncate(time.Second)
	if err := actRepo.CreateLog(ctx, &domain.ActivityLog{
		UserID:    &u.ID,
		EventType: "login",
		Message:   "Carol logged in",
		Severity:  "info",
		CreatedAt: now,
	}); err != nil {
		t.Fatalf("CreateLog failed: %v", err)
	}
	logs, logTotal, err := actRepo.ListLogs(ctx, 0, 10)
	if err != nil || logTotal != 1 || logs[0].Username != "carol" {
		t.Fatalf("ListLogs mismatch: total=%d logs=%+v err=%v", logTotal, logs, err)
	}

	hist, err := actRepo.CreatePlaybackHistory(ctx, &domain.PlaybackHistory{
		UserID:     u.ID,
		ItemID:     m1.ID,
		ClientName: "Pequod Web",
		DeviceName: "Chrome",
		PlayMethod: "DirectPlay",
		StartedAt:  now.Add(-30 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePlaybackHistory failed: %v", err)
	}
	if err := actRepo.FinishPlaybackHistory(ctx, hist.ID, now, 1800); err != nil {
		t.Fatalf("FinishPlaybackHistory failed: %v", err)
	}

	userHist, histTotal, err := actRepo.GetPlaybackHistoryByUser(ctx, u.ID, 0, 10)
	if err != nil || histTotal != 1 || userHist[0].DurationSeconds != 1800 || userHist[0].ItemTitle != "Movie 1" {
		t.Fatalf("GetPlaybackHistoryByUser mismatch: total=%d hist=%+v err=%v", histTotal, userHist, err)
	}

	stats, err := actRepo.GetPlaybackStats(ctx, nil)
	if err != nil || stats.TotalPlays != 1 || stats.TotalWatchSeconds != 1800 || stats.ActiveUsers != 1 || len(stats.TopItems) != 1 || len(stats.PlaysByUser) != 1 {
		t.Fatalf("GetPlaybackStats mismatch: %+v, err=%v", stats, err)
	}

	since := now.Add(-1 * time.Hour)
	statsSince, err := actRepo.GetPlaybackStats(ctx, &since)
	if err != nil || statsSince.TotalPlays != 1 {
		t.Fatalf("GetPlaybackStats(since) mismatch: %+v, err=%v", statsSince, err)
	}

	// Display Preferences
	if err := prefRepo.Upsert(ctx, &domain.DisplayPreference{
		ID:     "usersettings",
		UserID: u.ID,
		Client: "emby",
		Data:   `{"SortBy":"SortName"}`,
	}); err != nil {
		t.Fatalf("DisplayPreference Upsert failed: %v", err)
	}
	pref, err := prefRepo.Get(ctx, "usersettings", u.ID, "emby")
	if err != nil || pref.Data != `{"SortBy":"SortName"}` {
		t.Fatalf("DisplayPreference Get mismatch: %+v, err=%v", pref, err)
	}
	if _, err := prefRepo.Get(ctx, "missing", u.ID, "emby"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing display preference, got %v", err)
	}
}
