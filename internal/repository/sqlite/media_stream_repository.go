package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type mediaStreamRepository struct {
	db      DBTX
	queries *Queries
}

func NewMediaStreamRepository(db DBTX) repository.MediaStreamRepository {
	return &mediaStreamRepository{
		db:      db,
		queries: New(db),
	}
}

func (r *mediaStreamRepository) ReplaceForItem(ctx context.Context, itemID int64, streams []domain.MediaStream) error {
	insertAll := func(q *Queries) error {
		if err := q.DeleteMediaStreamsByItemID(ctx, itemID); err != nil {
			return err
		}
		for _, s := range streams {
			if _, err := q.CreateMediaStream(ctx, CreateMediaStreamParams{
				ItemID:       itemID,
				StreamIndex:  int64(s.StreamIndex),
				StreamType:   s.StreamType,
				Codec:        s.Codec,
				Profile:      toNullString(s.Profile),
				Language:     toNullString(s.Language),
				Title:        toNullString(s.Title),
				IsDefault:    boolToInt64(s.IsDefault),
				IsForced:     boolToInt64(s.IsForced),
				IsExternal:   boolToInt64(s.IsExternal),
				ExternalPath: toNullString(s.ExternalPath),
				Channels:     int64(s.Channels),
				SampleRate:   int64(s.SampleRate),
				Bitrate:      s.Bitrate,
				Width:        int64(s.Width),
				Height:       int64(s.Height),
				PixelFormat:  toNullString(s.PixelFormat),
			}); err != nil {
				return err
			}
		}
		return nil
	}

	if sqlDB, ok := r.db.(*sql.DB); ok {
		tx, err := sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := insertAll(r.queries.WithTx(tx)); err != nil {
			return err
		}
		return tx.Commit()
	}

	return insertAll(r.queries)
}

func (r *mediaStreamRepository) GetByItemID(ctx context.Context, itemID int64) ([]domain.MediaStream, error) {
	rows, err := r.queries.GetMediaStreamsByItemID(ctx, itemID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.MediaStream, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainMediaStream(row))
	}
	return res, nil
}

func (r *mediaStreamRepository) GetByItemAndIndex(ctx context.Context, itemID int64, streamIndex int) (*domain.MediaStream, error) {
	row, err := r.queries.GetMediaStreamByItemAndIndex(ctx, GetMediaStreamByItemAndIndexParams{
		ItemID:      itemID,
		StreamIndex: int64(streamIndex),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaStream(row), nil
}

func toDomainMediaStream(row MediaStream) *domain.MediaStream {
	return &domain.MediaStream{
		ID:           row.ID,
		ItemID:       row.ItemID,
		StreamIndex:  int(row.StreamIndex),
		StreamType:   row.StreamType,
		Codec:        row.Codec,
		Profile:      fromNullString(row.Profile),
		Language:     fromNullString(row.Language),
		Title:        fromNullString(row.Title),
		IsDefault:    row.IsDefault != 0,
		IsForced:     row.IsForced != 0,
		IsExternal:   row.IsExternal != 0,
		ExternalPath: fromNullString(row.ExternalPath),
		Channels:     int(row.Channels),
		SampleRate:   int(row.SampleRate),
		Bitrate:      row.Bitrate,
		Width:        int(row.Width),
		Height:       int(row.Height),
		PixelFormat:  fromNullString(row.PixelFormat),
	}
}
