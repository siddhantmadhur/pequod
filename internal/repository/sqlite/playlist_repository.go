package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type playlistRepository struct {
	db      DBTX
	queries *Queries
}

func NewPlaylistRepository(db DBTX) repository.PlaylistRepository {
	return &playlistRepository{
		db:      db,
		queries: New(db),
	}
}

func (r *playlistRepository) Create(ctx context.Context, pl *domain.Playlist) (*domain.Playlist, error) {
	plUUID := pl.UUID
	if plUUID == "" {
		plUUID = domain.NewUUID()
	}
	mediaType := pl.MediaType
	if mediaType == "" {
		mediaType = "video"
	}
	createdAt := pl.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreatePlaylist(ctx, CreatePlaylistParams{
		Uuid:      plUUID,
		Name:      pl.Name,
		OwnerID:   pl.OwnerID,
		MediaType: mediaType,
		CreatedAt: createdAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainPlaylist(row), nil
}

func (r *playlistRepository) GetByID(ctx context.Context, id int64) (*domain.Playlist, error) {
	row, err := r.queries.GetPlaylistByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainPlaylist(row), nil
}

func (r *playlistRepository) GetByUUID(ctx context.Context, uuid string) (*domain.Playlist, error) {
	row, err := r.queries.GetPlaylistByUUID(ctx, uuid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainPlaylist(row), nil
}

func (r *playlistRepository) GetByOwner(ctx context.Context, ownerID int64) ([]domain.Playlist, error) {
	rows, err := r.queries.GetPlaylistsByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Playlist, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainPlaylist(row))
	}
	return res, nil
}

func (r *playlistRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeletePlaylist(ctx, id)
}

func (r *playlistRepository) AddItems(ctx context.Context, playlistID int64, itemIDs []int64) error {
	if len(itemIDs) == 0 {
		return nil
	}

	addWith := func(q *Queries) error {
		maxOrder, err := q.GetPlaylistMaxSortOrder(ctx, playlistID)
		if err != nil {
			return err
		}
		nextOrder := maxOrder + 1
		for _, itemID := range itemIDs {
			if err := q.AddPlaylistItem(ctx, AddPlaylistItemParams{
				PlaylistID: playlistID,
				ItemID:     itemID,
				SortOrder:  nextOrder,
			}); err != nil {
				return err
			}
			nextOrder++
		}
		return nil
	}

	if sqlDB, ok := r.db.(*sql.DB); ok {
		tx, err := sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := addWith(r.queries.WithTx(tx)); err != nil {
			return err
		}
		return tx.Commit()
	}

	return addWith(r.queries)
}

func (r *playlistRepository) RemoveItems(ctx context.Context, playlistID int64, itemIDs []int64) error {
	if len(itemIDs) == 0 {
		return nil
	}
	return r.queries.RemovePlaylistItems(ctx, RemovePlaylistItemsParams{
		PlaylistID: playlistID,
		ItemIds:    itemIDs,
	})
}

func (r *playlistRepository) GetItems(ctx context.Context, playlistID int64) ([]domain.MediaItem, error) {
	rows, err := r.queries.GetPlaylistItems(ctx, playlistID)
	if err != nil {
		return nil, err
	}
	return toDomainMediaItems(rows), nil
}

func toDomainPlaylist(row Playlist) *domain.Playlist {
	return &domain.Playlist{
		ID:        row.ID,
		UUID:      row.Uuid,
		Name:      row.Name,
		OwnerID:   row.OwnerID,
		MediaType: row.MediaType,
		CreatedAt: row.CreatedAt,
	}
}
