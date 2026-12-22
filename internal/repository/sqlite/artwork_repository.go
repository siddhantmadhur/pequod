package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type artworkRepository struct {
	queries *Queries
}

func NewArtworkRepository(db DBTX) repository.ArtworkRepository {
	return &artworkRepository{
		queries: New(db),
	}
}

func (r *artworkRepository) Upsert(ctx context.Context, art *domain.Artwork) (*domain.Artwork, error) {
	tag := art.Tag
	if tag == "" {
		tag = domain.NewUUID()[:12]
	}
	row, err := r.queries.UpsertArtwork(ctx, UpsertArtworkParams{
		ItemID:      art.ItemID,
		ArtworkType: art.ArtworkType,
		SourceUrl:   toNullString(art.SourceURL),
		LocalPath:   toNullString(art.LocalPath),
		Blurhash:    toNullString(art.Blurhash),
		Width:       int64(art.Width),
		Height:      int64(art.Height),
		Tag:         tag,
	})
	if err != nil {
		return nil, err
	}
	return toDomainArtwork(row), nil
}

func (r *artworkRepository) GetByItemID(ctx context.Context, itemID int64) ([]domain.Artwork, error) {
	rows, err := r.queries.GetArtworkByItemID(ctx, itemID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Artwork, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainArtwork(row))
	}
	return res, nil
}

func (r *artworkRepository) GetByItemAndType(ctx context.Context, itemID int64, artworkType string) (*domain.Artwork, error) {
	row, err := r.queries.GetArtworkByItemAndType(ctx, GetArtworkByItemAndTypeParams{
		ItemID:      itemID,
		ArtworkType: artworkType,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainArtwork(row), nil
}

func (r *artworkRepository) DeleteByItemID(ctx context.Context, itemID int64) error {
	return r.queries.DeleteArtworkByItemID(ctx, itemID)
}

func toDomainArtwork(row Artwork) *domain.Artwork {
	return &domain.Artwork{
		ID:          row.ID,
		ItemID:      row.ItemID,
		ArtworkType: row.ArtworkType,
		SourceURL:   fromNullString(row.SourceUrl),
		LocalPath:   fromNullString(row.LocalPath),
		Blurhash:    fromNullString(row.Blurhash),
		Width:       int(row.Width),
		Height:      int(row.Height),
		Tag:         row.Tag,
	}
}
