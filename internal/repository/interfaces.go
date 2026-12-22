package repository

import (
	"context"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
)

type ItemFilter struct {
	UserID            int64
	LibraryIDs        []int64
	EnforceLibraryACL bool
	LibraryID         *int64
	ParentID          *int64
	SeriesID          *int64
	MediaTypes        []string
	Genres            []string
	SearchTerm        string
	IsPlayed          *bool
	IsFavorite        *bool
	IsResume          *bool
	Recursive         bool
	SortBy            string // "title" | "date_added" | "release_date" | "rating" | "random" | "episode"
	SortOrder         string // "asc" | "desc"
	Offset            int
	Limit             int
}

type UserRepository interface {
	Create(ctx context.Context, user *domain.User) (*domain.User, error)
	Update(ctx context.Context, user *domain.User) error
	UpdatePassword(ctx context.Context, id int64, passwordHash []byte) error
	UpdateLastLogin(ctx context.Context, id int64, at time.Time) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*domain.User, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.User, error)
	GetByUsername(ctx context.Context, username string) (*domain.User, error)
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	GetAdmin(ctx context.Context) (*domain.User, error)
	GetAll(ctx context.Context) ([]domain.User, error)
	Count(ctx context.Context) (int64, error)
	SetLibraryAccess(ctx context.Context, userID int64, libraryIDs []int64) error
	GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error)
}

type OAuthRepository interface {
	Create(ctx context.Context, identity *domain.OAuthIdentity) (*domain.OAuthIdentity, error)
	GetByProviderUser(ctx context.Context, provider, providerUserID string) (*domain.OAuthIdentity, error)
	GetByUserID(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error)
	DeleteByUserAndProvider(ctx context.Context, userID int64, provider string) error
}

type InviteRepository interface {
	Create(ctx context.Context, invite *domain.Invite) (*domain.Invite, error)
	GetByToken(ctx context.Context, token string) (*domain.Invite, error)
	GetByID(ctx context.Context, id int64) (*domain.Invite, error)
	GetAll(ctx context.Context) ([]domain.Invite, error)
	IncrementUseCount(ctx context.Context, id int64) error
	Delete(ctx context.Context, id int64) error
}

type AppPasswordRepository interface {
	Create(ctx context.Context, ap *domain.JellyfinAppPassword) (*domain.JellyfinAppPassword, error)
	GetByID(ctx context.Context, id int64) (*domain.JellyfinAppPassword, error)
	GetByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error)
	GetActiveByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error)
	UpdateLastUsed(ctx context.Context, id int64, at time.Time) error
	Revoke(ctx context.Context, id int64, revokedAt time.Time) error
	Delete(ctx context.Context, id int64) error
}

type SessionRepository interface {
	Create(ctx context.Context, session *domain.Session) error
	GetByID(ctx context.Context, id string) (*domain.Session, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, error)
	GetByUserID(ctx context.Context, userID int64) ([]domain.Session, error)
	GetActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error)
	TouchActivity(ctx context.Context, id string, at time.Time) error
	Delete(ctx context.Context, id string) error
	DeleteByUserID(ctx context.Context, userID int64) error
	DeleteByAppPasswordID(ctx context.Context, appPasswordID int64) error
	DeleteExpired(ctx context.Context, before time.Time) error
}

type LibraryRepository interface {
	Create(ctx context.Context, lib *domain.MediaLibrary) (*domain.MediaLibrary, error)
	Update(ctx context.Context, lib *domain.MediaLibrary) error
	UpdateLastScanned(ctx context.Context, id int64, at time.Time) error
	Delete(ctx context.Context, id int64) error
	GetAll(ctx context.Context) ([]domain.MediaLibrary, error)
	GetByID(ctx context.Context, id int64) (*domain.MediaLibrary, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.MediaLibrary, error)
	GetAccessibleByUser(ctx context.Context, userID int64, allLibraries bool) ([]domain.MediaLibrary, error)
}

type MediaItemRepository interface {
	Upsert(ctx context.Context, item *domain.MediaItem) (*domain.MediaItem, error)
	Update(ctx context.Context, item *domain.MediaItem) error
	Delete(ctx context.Context, id int64) error
	DeleteByFilePathNotIn(ctx context.Context, libraryID int64, existingPaths []string) (int64, error)
	DeleteEmptyContainers(ctx context.Context, libraryID int64) (int64, error)
	GetByID(ctx context.Context, id int64) (*domain.MediaItem, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.MediaItem, error)
	GetByFilePath(ctx context.Context, filePath string) (*domain.MediaItem, error)
	GetByLibraryID(ctx context.Context, libraryID int64) ([]domain.MediaItem, error)
	GetByParentID(ctx context.Context, parentID int64) ([]domain.MediaItem, error)
	GetBySeriesID(ctx context.Context, seriesID int64) ([]domain.MediaItem, error)
	FindSeason(ctx context.Context, seriesID int64, seasonNumber int) (*domain.MediaItem, error)
	FindSeriesByPath(ctx context.Context, libraryID int64, dirPath string) (*domain.MediaItem, error)
	QueryItems(ctx context.Context, filter ItemFilter) ([]domain.MediaItem, int64, error)
	GetNextUp(ctx context.Context, userID int64, allowedLibraryIDs []int64, enforceACL bool, seriesID *int64, limit int) ([]domain.MediaItem, error)
	GetGenres(ctx context.Context, allowedLibraryIDs []int64, enforceACL bool, libraryID *int64) ([]string, error)
}

type MediaStreamRepository interface {
	ReplaceForItem(ctx context.Context, itemID int64, streams []domain.MediaStream) error
	GetByItemID(ctx context.Context, itemID int64) ([]domain.MediaStream, error)
	GetByItemAndIndex(ctx context.Context, itemID int64, streamIndex int) (*domain.MediaStream, error)
}

type ArtworkRepository interface {
	Upsert(ctx context.Context, art *domain.Artwork) (*domain.Artwork, error)
	GetByItemID(ctx context.Context, itemID int64) ([]domain.Artwork, error)
	GetByItemAndType(ctx context.Context, itemID int64, artworkType string) (*domain.Artwork, error)
	DeleteByItemID(ctx context.Context, itemID int64) error
}

type UserMediaStateRepository interface {
	Upsert(ctx context.Context, state *domain.UserMediaState) error
	Get(ctx context.Context, userID, itemID int64) (*domain.UserMediaState, error)
	GetByUserAndItemIDs(ctx context.Context, userID int64, itemIDs []int64) (map[int64]domain.UserMediaState, error)
	SetPlayed(ctx context.Context, userID, itemID int64, played bool, playedAt time.Time) error
	SetFavorite(ctx context.Context, userID, itemID int64, favorite bool) error
	UpdatePosition(ctx context.Context, userID, itemID int64, positionTicks int64, at time.Time) error
}

type CollectionRepository interface {
	Create(ctx context.Context, col *domain.Collection) (*domain.Collection, error)
	GetByID(ctx context.Context, id int64) (*domain.Collection, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.Collection, error)
	GetAll(ctx context.Context) ([]domain.Collection, error)
	Delete(ctx context.Context, id int64) error
	AddItems(ctx context.Context, collectionID int64, itemIDs []int64) error
	RemoveItems(ctx context.Context, collectionID int64, itemIDs []int64) error
	GetItems(ctx context.Context, collectionID int64) ([]domain.MediaItem, error)
}

type PlaylistRepository interface {
	Create(ctx context.Context, pl *domain.Playlist) (*domain.Playlist, error)
	GetByID(ctx context.Context, id int64) (*domain.Playlist, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.Playlist, error)
	GetByOwner(ctx context.Context, ownerID int64) ([]domain.Playlist, error)
	Delete(ctx context.Context, id int64) error
	AddItems(ctx context.Context, playlistID int64, itemIDs []int64) error
	RemoveItems(ctx context.Context, playlistID int64, itemIDs []int64) error
	GetItems(ctx context.Context, playlistID int64) ([]domain.MediaItem, error)
}

type ActivityRepository interface {
	CreateLog(ctx context.Context, log *domain.ActivityLog) error
	ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error)
	CreatePlaybackHistory(ctx context.Context, hist *domain.PlaybackHistory) (*domain.PlaybackHistory, error)
	FinishPlaybackHistory(ctx context.Context, id int64, endedAt time.Time, durationSeconds int64) error
	GetPlaybackHistoryByUser(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error)
	GetPlaybackStats(ctx context.Context, since *time.Time) (*domain.PlaybackStats, error)
}

type DisplayPreferenceRepository interface {
	Upsert(ctx context.Context, pref *domain.DisplayPreference) error
	Get(ctx context.Context, id string, userID int64, client string) (*domain.DisplayPreference, error)
}
