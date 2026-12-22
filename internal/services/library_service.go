package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type LibraryService interface {
	GetLibraries(ctx context.Context, user *domain.User) ([]domain.MediaLibrary, error)
	GetAllLibraries(ctx context.Context) ([]domain.MediaLibrary, error)
	GetLibrary(ctx context.Context, id int64) (*domain.MediaLibrary, error)
	AddLibrary(ctx context.Context, currentUser *domain.User, name, path, mediaType, description string) (*domain.MediaLibrary, error)
	UpdateLibrary(ctx context.Context, id int64, name, description *string, scanEnabled *bool) (*domain.MediaLibrary, error)
	DeleteLibrary(ctx context.Context, id int64) error
	TriggerScan(ctx context.Context, id int64) error
	ListFolders(directory string) ([]domain.FolderItem, error)

	GetLibraryByUUID(ctx context.Context, user *domain.User, libUUID string) (*domain.MediaLibrary, error)
	QueryItems(ctx context.Context, user *domain.User, filter repository.ItemFilter) ([]domain.MediaItem, int64, error)
	GetItem(ctx context.Context, user *domain.User, itemID int64) (*domain.MediaItem, error)
	GetItemByUUID(ctx context.Context, user *domain.User, itemUUID string) (*domain.MediaItem, error)
	GetChildren(ctx context.Context, user *domain.User, parentID int64) ([]domain.MediaItem, error)
	GetSeasons(ctx context.Context, user *domain.User, seriesID int64) ([]domain.MediaItem, error)
	GetEpisodes(ctx context.Context, user *domain.User, seriesID int64, seasonNumber *int) ([]domain.MediaItem, error)
	GetContinueWatching(ctx context.Context, user *domain.User, limit int) ([]domain.MediaItem, error)
	GetNextUp(ctx context.Context, user *domain.User, seriesID *int64, limit int) ([]domain.MediaItem, error)
	GetLatest(ctx context.Context, user *domain.User, libraryID *int64, limit int) ([]domain.MediaItem, error)
	GetGenres(ctx context.Context, user *domain.User, libraryID *int64) ([]string, error)
	UpdateProgress(ctx context.Context, user *domain.User, itemID int64, positionTicks int64) (*domain.UserMediaState, error)
	SetPlayed(ctx context.Context, user *domain.User, itemID int64, played bool) (*domain.UserMediaState, error)
	SetFavorite(ctx context.Context, user *domain.User, itemID int64, favorite bool) (*domain.UserMediaState, error)

	CreateCollection(ctx context.Context, user *domain.User, name, overview string, itemIDs []int64) (*domain.Collection, error)
	ListCollections(ctx context.Context) ([]domain.Collection, error)
	GetCollection(ctx context.Context, user *domain.User, id int64) (*domain.Collection, []domain.MediaItem, error)
	GetCollectionByUUID(ctx context.Context, user *domain.User, colUUID string) (*domain.Collection, []domain.MediaItem, error)
	DeleteCollection(ctx context.Context, user *domain.User, id int64) error
	AddCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error
	RemoveCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error

	CreatePlaylist(ctx context.Context, user *domain.User, name, mediaType string, itemIDs []int64) (*domain.Playlist, error)
	ListPlaylists(ctx context.Context, user *domain.User) ([]domain.Playlist, error)
	GetPlaylist(ctx context.Context, user *domain.User, id int64) (*domain.Playlist, []domain.MediaItem, error)
	GetPlaylistByUUID(ctx context.Context, user *domain.User, plUUID string) (*domain.Playlist, []domain.MediaItem, error)
	DeletePlaylist(ctx context.Context, user *domain.User, id int64) error
	AddPlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error
	RemovePlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error
}

type libraryService struct {
	libraryRepo    repository.LibraryRepository
	itemRepo       repository.MediaItemRepository
	streamRepo     repository.MediaStreamRepository
	artworkRepo    repository.ArtworkRepository
	stateRepo      repository.UserMediaStateRepository
	collectionRepo repository.CollectionRepository
	playlistRepo   repository.PlaylistRepository
	userRepo       repository.UserRepository
	scanner        ScannerService
	watcher        WatcherService
}

func NewLibraryService(
	libraryRepo repository.LibraryRepository,
	itemRepo repository.MediaItemRepository,
	streamRepo repository.MediaStreamRepository,
	artworkRepo repository.ArtworkRepository,
	stateRepo repository.UserMediaStateRepository,
	collectionRepo repository.CollectionRepository,
	playlistRepo repository.PlaylistRepository,
	userRepo repository.UserRepository,
	scanner ScannerService,
	watcher WatcherService,
) LibraryService {
	return &libraryService{
		libraryRepo:    libraryRepo,
		itemRepo:       itemRepo,
		streamRepo:     streamRepo,
		artworkRepo:    artworkRepo,
		stateRepo:      stateRepo,
		collectionRepo: collectionRepo,
		playlistRepo:   playlistRepo,
		userRepo:       userRepo,
		scanner:        scanner,
		watcher:        watcher,
	}
}

func (s *libraryService) resolveAllowedLibraryIDs(ctx context.Context, user *domain.User) ([]int64, bool, error) {
	if user == nil || user.IsAdmin() || user.Permissions.AllLibraries {
		return nil, false, nil
	}
	ids, err := s.userRepo.GetLibraryAccess(ctx, user.ID)
	if err != nil {
		return nil, true, err
	}
	return ids, true, nil
}

func (s *libraryService) checkLibraryAccess(ctx context.Context, user *domain.User, libraryID int64) error {
	allowedIDs, enforceACL, err := s.resolveAllowedLibraryIDs(ctx, user)
	if err != nil {
		return err
	}
	if enforceACL && !slices.Contains(allowedIDs, libraryID) {
		return domain.ErrForbidden
	}
	return nil
}

func (s *libraryService) hydrateItem(ctx context.Context, user *domain.User, item *domain.MediaItem) {
	if item == nil {
		return
	}
	if s.streamRepo != nil && len(item.Streams) == 0 {
		if streams, err := s.streamRepo.GetByItemID(ctx, item.ID); err == nil {
			item.Streams = streams
		}
	}
	if s.artworkRepo != nil && len(item.Artwork) == 0 {
		if arts, err := s.artworkRepo.GetByItemID(ctx, item.ID); err == nil {
			item.Artwork = arts
		}
	}
	if s.stateRepo != nil && user != nil && item.UserState == nil {
		if st, err := s.stateRepo.Get(ctx, user.ID, item.ID); err == nil {
			item.UserState = st
		}
	}
}

func (s *libraryService) GetLibraries(ctx context.Context, user *domain.User) ([]domain.MediaLibrary, error) {
	if user == nil {
		return s.libraryRepo.GetAll(ctx)
	}
	return s.libraryRepo.GetAccessibleByUser(ctx, user.ID, user.IsAdmin() || user.Permissions.AllLibraries)
}

func (s *libraryService) GetAllLibraries(ctx context.Context) ([]domain.MediaLibrary, error) {
	return s.libraryRepo.GetAll(ctx)
}

func (s *libraryService) GetLibrary(ctx context.Context, id int64) (*domain.MediaLibrary, error) {
	return s.libraryRepo.GetByID(ctx, id)
}

func (s *libraryService) GetLibraryByUUID(ctx context.Context, user *domain.User, libUUID string) (*domain.MediaLibrary, error) {
	norm := domain.NormalizeUUID(libUUID)
	if norm == "" {
		return nil, domain.ErrInvalidInput
	}
	lib, err := s.libraryRepo.GetByUUID(ctx, norm)
	if err != nil {
		return nil, err
	}
	if err := s.checkLibraryAccess(ctx, user, lib.ID); err != nil {
		return nil, err
	}
	return lib, nil
}

func (s *libraryService) AddLibrary(ctx context.Context, currentUser *domain.User, name, path, mediaType, description string) (*domain.MediaLibrary, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, domain.ErrInvalidInput
	}
	cleanPath = filepath.Clean(cleanPath)

	normType := strings.ToLower(strings.TrimSpace(mediaType))
	if normType != domain.LibraryTypeMovies && normType != domain.LibraryTypeSeries {
		return nil, domain.ErrInvalidInput
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = filepath.Base(cleanPath)
	}

	var userID int64
	if currentUser != nil {
		userID = currentUser.ID
	} else {
		admin, err := s.userRepo.GetAdmin(ctx)
		if err != nil {
			return nil, err
		}
		userID = admin.ID
	}

	lib, err := s.libraryRepo.Create(ctx, &domain.MediaLibrary{
		UUID:        domain.NewUUID(),
		Name:        trimmedName,
		Description: strings.TrimSpace(description),
		DevicePath:  cleanPath,
		MediaType:   normType,
		OwnerID:     userID,
		ScanEnabled: true,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}

	if s.watcher != nil {
		_ = s.watcher.AddLibrary(lib)
	}

	if s.scanner != nil {
		libCopy := *lib
		go func() {
			_ = s.scanner.ScanLibrary(context.Background(), &libCopy)
		}()
	}

	return lib, nil
}

func (s *libraryService) UpdateLibrary(ctx context.Context, id int64, name, description *string, scanEnabled *bool) (*domain.MediaLibrary, error) {
	lib, err := s.libraryRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" {
			return nil, domain.ErrInvalidInput
		}
		lib.Name = trimmed
	}
	if description != nil {
		lib.Description = strings.TrimSpace(*description)
	}
	if scanEnabled != nil {
		lib.ScanEnabled = *scanEnabled
	}

	if err := s.libraryRepo.Update(ctx, lib); err != nil {
		return nil, err
	}

	if s.watcher != nil && scanEnabled != nil {
		if lib.ScanEnabled {
			_ = s.watcher.AddLibrary(lib)
		} else {
			_ = s.watcher.RemoveLibrary(lib.ID)
		}
	}

	return lib, nil
}

func (s *libraryService) DeleteLibrary(ctx context.Context, id int64) error {
	if _, err := s.libraryRepo.GetByID(ctx, id); err != nil {
		return err
	}
	if s.watcher != nil {
		_ = s.watcher.RemoveLibrary(id)
	}
	return s.libraryRepo.Delete(ctx, id)
}

func (s *libraryService) TriggerScan(ctx context.Context, id int64) error {
	lib, err := s.libraryRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if s.scanner == nil {
		return nil
	}
	libCopy := *lib
	go func() {
		_ = s.scanner.ScanLibrary(context.Background(), &libCopy)
	}()
	return nil
}

func (s *libraryService) ListFolders(directory string) ([]domain.FolderItem, error) {
	if strings.TrimSpace(directory) == "" {
		directory = "/"
	}
	cleanDir := filepath.Clean(directory)

	entries, err := os.ReadDir(cleanDir)
	if err != nil {
		return nil, fmt.Errorf("could not read directory: %w", err)
	}

	folders := make([]domain.FolderItem, 0)
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			folders = append(folders, domain.FolderItem{
				Name: entry.Name(),
				Path: filepath.Join(cleanDir, entry.Name()),
			})
		}
	}
	sort.Slice(folders, func(i, j int) bool {
		return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
	})
	return folders, nil
}

func (s *libraryService) QueryItems(ctx context.Context, user *domain.User, filter repository.ItemFilter) ([]domain.MediaItem, int64, error) {
	if user != nil {
		filter.UserID = user.ID
	}
	allowedIDs, enforceACL, err := s.resolveAllowedLibraryIDs(ctx, user)
	if err != nil {
		return nil, 0, err
	}
	if enforceACL {
		filter.EnforceLibraryACL = true
		if len(filter.LibraryIDs) > 0 {
			var intersection []int64
			for _, id := range filter.LibraryIDs {
				if slices.Contains(allowedIDs, id) {
					intersection = append(intersection, id)
				}
			}
			filter.LibraryIDs = intersection
		} else {
			filter.LibraryIDs = allowedIDs
		}
	}
	return s.itemRepo.QueryItems(ctx, filter)
}

func (s *libraryService) GetItem(ctx context.Context, user *domain.User, itemID int64) (*domain.MediaItem, error) {
	item, err := s.itemRepo.GetByID(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if err := s.checkLibraryAccess(ctx, user, item.LibraryID); err != nil {
		return nil, err
	}
	s.hydrateItem(ctx, user, item)
	return item, nil
}

func (s *libraryService) GetItemByUUID(ctx context.Context, user *domain.User, itemUUID string) (*domain.MediaItem, error) {
	norm := domain.NormalizeUUID(itemUUID)
	if norm == "" {
		return nil, domain.ErrInvalidInput
	}
	item, err := s.itemRepo.GetByUUID(ctx, norm)
	if err != nil {
		return nil, err
	}
	if err := s.checkLibraryAccess(ctx, user, item.LibraryID); err != nil {
		return nil, err
	}
	s.hydrateItem(ctx, user, item)
	return item, nil
}

func (s *libraryService) GetChildren(ctx context.Context, user *domain.User, parentID int64) ([]domain.MediaItem, error) {
	parent, err := s.GetItem(ctx, user, parentID)
	if err != nil {
		return nil, err
	}
	sortBy := "title"
	if parent.MediaType == domain.MediaTypeSeries || parent.MediaType == domain.MediaTypeSeason {
		sortBy = "episode"
	}
	items, _, err := s.QueryItems(ctx, user, repository.ItemFilter{
		ParentID:  &parent.ID,
		SortBy:    sortBy,
		SortOrder: "asc",
	})
	return items, err
}

func (s *libraryService) GetSeasons(ctx context.Context, user *domain.User, seriesID int64) ([]domain.MediaItem, error) {
	if _, err := s.GetItem(ctx, user, seriesID); err != nil {
		return nil, err
	}
	items, _, err := s.QueryItems(ctx, user, repository.ItemFilter{
		SeriesID:   &seriesID,
		MediaTypes: []string{domain.MediaTypeSeason},
		SortBy:     "episode",
		SortOrder:  "asc",
	})
	return items, err
}

func (s *libraryService) GetEpisodes(ctx context.Context, user *domain.User, seriesID int64, seasonNumber *int) ([]domain.MediaItem, error) {
	if _, err := s.GetItem(ctx, user, seriesID); err != nil {
		return nil, err
	}

	filter := repository.ItemFilter{
		SeriesID:   &seriesID,
		MediaTypes: []string{domain.MediaTypeEpisode},
		SortBy:     "episode",
		SortOrder:  "asc",
	}

	if seasonNumber != nil {
		season, err := s.itemRepo.FindSeason(ctx, seriesID, *seasonNumber)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return []domain.MediaItem{}, nil
			}
			return nil, err
		}
		filter.ParentID = &season.ID
	}

	items, _, err := s.QueryItems(ctx, user, filter)
	return items, err
}

func (s *libraryService) GetContinueWatching(ctx context.Context, user *domain.User, limit int) ([]domain.MediaItem, error) {
	if limit <= 0 {
		limit = 20
	}
	isResume := true
	items, _, err := s.QueryItems(ctx, user, repository.ItemFilter{
		MediaTypes: []string{domain.MediaTypeMovie, domain.MediaTypeEpisode},
		IsResume:   &isResume,
		Recursive:  true,
		Limit:      limit,
	})
	return items, err
}

func (s *libraryService) GetNextUp(ctx context.Context, user *domain.User, seriesID *int64, limit int) ([]domain.MediaItem, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if limit <= 0 {
		limit = 20
	}
	allowedIDs, enforceACL, err := s.resolveAllowedLibraryIDs(ctx, user)
	if err != nil {
		return nil, err
	}
	return s.itemRepo.GetNextUp(ctx, user.ID, allowedIDs, enforceACL, seriesID, limit)
}

func (s *libraryService) GetLatest(ctx context.Context, user *domain.User, libraryID *int64, limit int) ([]domain.MediaItem, error) {
	if limit <= 0 {
		limit = 20
	}
	items, _, err := s.QueryItems(ctx, user, repository.ItemFilter{
		LibraryID:  libraryID,
		MediaTypes: []string{domain.MediaTypeMovie, domain.MediaTypeSeries},
		SortBy:     "date_added",
		SortOrder:  "desc",
		Recursive:  true,
		Limit:      limit,
	})
	return items, err
}

func (s *libraryService) GetGenres(ctx context.Context, user *domain.User, libraryID *int64) ([]string, error) {
	allowedIDs, enforceACL, err := s.resolveAllowedLibraryIDs(ctx, user)
	if err != nil {
		return nil, err
	}
	if libraryID != nil && enforceACL && !slices.Contains(allowedIDs, *libraryID) {
		return []string{}, nil
	}
	return s.itemRepo.GetGenres(ctx, allowedIDs, enforceACL, libraryID)
}

func (s *libraryService) UpdateProgress(ctx context.Context, user *domain.User, itemID int64, positionTicks int64) (*domain.UserMediaState, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if _, err := s.GetItem(ctx, user, itemID); err != nil {
		return nil, err
	}
	if positionTicks < 0 {
		positionTicks = 0
	}
	if err := s.stateRepo.UpdatePosition(ctx, user.ID, itemID, positionTicks, time.Now().UTC()); err != nil {
		return nil, err
	}
	return s.stateRepo.Get(ctx, user.ID, itemID)
}

func (s *libraryService) SetPlayed(ctx context.Context, user *domain.User, itemID int64, played bool) (*domain.UserMediaState, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if _, err := s.GetItem(ctx, user, itemID); err != nil {
		return nil, err
	}
	if err := s.stateRepo.SetPlayed(ctx, user.ID, itemID, played, time.Now().UTC()); err != nil {
		return nil, err
	}
	return s.stateRepo.Get(ctx, user.ID, itemID)
}

func (s *libraryService) SetFavorite(ctx context.Context, user *domain.User, itemID int64, favorite bool) (*domain.UserMediaState, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if _, err := s.GetItem(ctx, user, itemID); err != nil {
		return nil, err
	}
	if err := s.stateRepo.SetFavorite(ctx, user.ID, itemID, favorite); err != nil {
		return nil, err
	}
	return s.stateRepo.Get(ctx, user.ID, itemID)
}

func (s *libraryService) validateItemsLibraryAccess(ctx context.Context, user *domain.User, itemIDs []int64) error {
	if len(itemIDs) == 0 {
		return nil
	}
	for _, itemID := range itemIDs {
		item, err := s.itemRepo.GetByID(ctx, itemID)
		if err != nil {
			return err
		}
		if err := s.checkLibraryAccess(ctx, user, item.LibraryID); err != nil {
			return err
		}
	}
	return nil
}

func (s *libraryService) filterItemsByLibraryAccess(ctx context.Context, user *domain.User, items []domain.MediaItem) ([]domain.MediaItem, error) {
	if user == nil || len(items) == 0 {
		return items, nil
	}
	allowedIDs, enforceACL, err := s.resolveAllowedLibraryIDs(ctx, user)
	if err != nil {
		return nil, err
	}
	if !enforceACL {
		return items, nil
	}
	filtered := make([]domain.MediaItem, 0, len(items))
	for _, item := range items {
		if slices.Contains(allowedIDs, item.LibraryID) {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *libraryService) checkCollectionAccess(user *domain.User, col *domain.Collection) error {
	if user == nil {
		return domain.ErrUnauthorized
	}
	if col.CreatedBy != user.ID && !user.IsAdmin() {
		return domain.ErrForbidden
	}
	return nil
}

func (s *libraryService) CreateCollection(ctx context.Context, user *domain.User, name, overview string, itemIDs []int64) (*domain.Collection, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, domain.ErrInvalidInput
	}
	if err := s.validateItemsLibraryAccess(ctx, user, itemIDs); err != nil {
		return nil, err
	}
	col, err := s.collectionRepo.Create(ctx, &domain.Collection{
		UUID:      domain.NewUUID(),
		Name:      trimmed,
		Overview:  strings.TrimSpace(overview),
		CreatedBy: user.ID,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}
	if len(itemIDs) > 0 {
		if err := s.collectionRepo.AddItems(ctx, col.ID, itemIDs); err != nil {
			return nil, err
		}
	}
	return col, nil
}

func (s *libraryService) ListCollections(ctx context.Context) ([]domain.Collection, error) {
	return s.collectionRepo.GetAll(ctx)
}

func (s *libraryService) GetCollection(ctx context.Context, user *domain.User, id int64) (*domain.Collection, []domain.MediaItem, error) {
	col, err := s.collectionRepo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.collectionRepo.GetItems(ctx, col.ID)
	if err != nil {
		return nil, nil, err
	}
	items, err = s.filterItemsByLibraryAccess(ctx, user, items)
	if err != nil {
		return nil, nil, err
	}
	return col, items, nil
}

func (s *libraryService) GetCollectionByUUID(ctx context.Context, user *domain.User, colUUID string) (*domain.Collection, []domain.MediaItem, error) {
	norm := domain.NormalizeUUID(colUUID)
	if norm == "" {
		return nil, nil, domain.ErrInvalidInput
	}
	col, err := s.collectionRepo.GetByUUID(ctx, norm)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.collectionRepo.GetItems(ctx, col.ID)
	if err != nil {
		return nil, nil, err
	}
	items, err = s.filterItemsByLibraryAccess(ctx, user, items)
	if err != nil {
		return nil, nil, err
	}
	return col, items, nil
}

func (s *libraryService) DeleteCollection(ctx context.Context, user *domain.User, id int64) error {
	col, err := s.collectionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkCollectionAccess(user, col); err != nil {
		return err
	}
	return s.collectionRepo.Delete(ctx, id)
}

func (s *libraryService) AddCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	col, err := s.collectionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkCollectionAccess(user, col); err != nil {
		return err
	}
	if err := s.validateItemsLibraryAccess(ctx, user, itemIDs); err != nil {
		return err
	}
	return s.collectionRepo.AddItems(ctx, id, itemIDs)
}

func (s *libraryService) RemoveCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	col, err := s.collectionRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkCollectionAccess(user, col); err != nil {
		return err
	}
	return s.collectionRepo.RemoveItems(ctx, id, itemIDs)
}

func (s *libraryService) CreatePlaylist(ctx context.Context, user *domain.User, name, mediaType string, itemIDs []int64) (*domain.Playlist, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, domain.ErrInvalidInput
	}
	if err := s.validateItemsLibraryAccess(ctx, user, itemIDs); err != nil {
		return nil, err
	}
	mt := strings.TrimSpace(mediaType)
	if mt == "" {
		mt = "video"
	}
	pl, err := s.playlistRepo.Create(ctx, &domain.Playlist{
		UUID:      domain.NewUUID(),
		Name:      trimmed,
		OwnerID:   user.ID,
		MediaType: mt,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return nil, err
	}
	if len(itemIDs) > 0 {
		if err := s.playlistRepo.AddItems(ctx, pl.ID, itemIDs); err != nil {
			return nil, err
		}
	}
	return pl, nil
}

func (s *libraryService) ListPlaylists(ctx context.Context, user *domain.User) ([]domain.Playlist, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	return s.playlistRepo.GetByOwner(ctx, user.ID)
}

func (s *libraryService) checkPlaylistAccess(user *domain.User, pl *domain.Playlist) error {
	if user == nil {
		return domain.ErrUnauthorized
	}
	if pl.OwnerID != user.ID && !user.IsAdmin() {
		return domain.ErrForbidden
	}
	return nil
}

func (s *libraryService) GetPlaylist(ctx context.Context, user *domain.User, id int64) (*domain.Playlist, []domain.MediaItem, error) {
	pl, err := s.playlistRepo.GetByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkPlaylistAccess(user, pl); err != nil {
		return nil, nil, err
	}
	items, err := s.playlistRepo.GetItems(ctx, pl.ID)
	if err != nil {
		return nil, nil, err
	}
	items, err = s.filterItemsByLibraryAccess(ctx, user, items)
	if err != nil {
		return nil, nil, err
	}
	return pl, items, nil
}

func (s *libraryService) GetPlaylistByUUID(ctx context.Context, user *domain.User, plUUID string) (*domain.Playlist, []domain.MediaItem, error) {
	norm := domain.NormalizeUUID(plUUID)
	if norm == "" {
		return nil, nil, domain.ErrInvalidInput
	}
	pl, err := s.playlistRepo.GetByUUID(ctx, norm)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkPlaylistAccess(user, pl); err != nil {
		return nil, nil, err
	}
	items, err := s.playlistRepo.GetItems(ctx, pl.ID)
	if err != nil {
		return nil, nil, err
	}
	items, err = s.filterItemsByLibraryAccess(ctx, user, items)
	if err != nil {
		return nil, nil, err
	}
	return pl, items, nil
}

func (s *libraryService) DeletePlaylist(ctx context.Context, user *domain.User, id int64) error {
	pl, err := s.playlistRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkPlaylistAccess(user, pl); err != nil {
		return err
	}
	return s.playlistRepo.Delete(ctx, id)
}

func (s *libraryService) AddPlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	pl, err := s.playlistRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkPlaylistAccess(user, pl); err != nil {
		return err
	}
	if err := s.validateItemsLibraryAccess(ctx, user, itemIDs); err != nil {
		return err
	}
	return s.playlistRepo.AddItems(ctx, id, itemIDs)
}

func (s *libraryService) RemovePlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	pl, err := s.playlistRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.checkPlaylistAccess(user, pl); err != nil {
		return err
	}
	return s.playlistRepo.RemoveItems(ctx, id, itemIDs)
}
