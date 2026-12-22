package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type userMediaStateRepository struct {
	queries *Queries
}

func NewUserMediaStateRepository(db DBTX) repository.UserMediaStateRepository {
	return &userMediaStateRepository{
		queries: New(db),
	}
}

func (r *userMediaStateRepository) Upsert(ctx context.Context, state *domain.UserMediaState) error {
	return r.queries.UpsertUserMediaState(ctx, UpsertUserMediaStateParams{
		UserID:        state.UserID,
		ItemID:        state.ItemID,
		PositionTicks: state.PositionTicks,
		Played:        boolToInt64(state.Played),
		PlayCount:     int64(state.PlayCount),
		IsFavorite:    boolToInt64(state.IsFavorite),
		LastPlayedAt:  toNullTimePtr(state.LastPlayedAt),
	})
}

func (r *userMediaStateRepository) Get(ctx context.Context, userID, itemID int64) (*domain.UserMediaState, error) {
	row, err := r.queries.GetUserMediaState(ctx, GetUserMediaStateParams{
		UserID: userID,
		ItemID: itemID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUserMediaState(row), nil
}

func (r *userMediaStateRepository) GetByUserAndItemIDs(ctx context.Context, userID int64, itemIDs []int64) (map[int64]domain.UserMediaState, error) {
	if len(itemIDs) == 0 {
		return map[int64]domain.UserMediaState{}, nil
	}
	rows, err := r.queries.GetUserMediaStatesByItemIDs(ctx, GetUserMediaStatesByItemIDsParams{
		UserID:  userID,
		ItemIds: itemIDs,
	})
	if err != nil {
		return nil, err
	}
	res := make(map[int64]domain.UserMediaState, len(rows))
	for _, row := range rows {
		res[row.ItemID] = *toDomainUserMediaState(row)
	}
	return res, nil
}

func (r *userMediaStateRepository) SetPlayed(ctx context.Context, userID, itemID int64, played bool, playedAt time.Time) error {
	if played {
		if playedAt.IsZero() {
			playedAt = time.Now().UTC()
		}
		return r.queries.MarkItemPlayed(ctx, MarkItemPlayedParams{
			UserID:       userID,
			ItemID:       itemID,
			LastPlayedAt: sql.NullTime{Time: playedAt, Valid: true},
		})
	}
	return r.queries.MarkItemUnplayed(ctx, MarkItemUnplayedParams{
		UserID: userID,
		ItemID: itemID,
	})
}

func (r *userMediaStateRepository) SetFavorite(ctx context.Context, userID, itemID int64, favorite bool) error {
	return r.queries.SetItemFavorite(ctx, SetItemFavoriteParams{
		UserID:     userID,
		ItemID:     itemID,
		IsFavorite: boolToInt64(favorite),
	})
}

func (r *userMediaStateRepository) UpdatePosition(ctx context.Context, userID, itemID int64, positionTicks int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.queries.UpdateItemPosition(ctx, UpdateItemPositionParams{
		UserID:        userID,
		ItemID:        itemID,
		PositionTicks: positionTicks,
		LastPlayedAt:  sql.NullTime{Time: at, Valid: true},
	})
}

func toDomainUserMediaState(row UserMediaState) *domain.UserMediaState {
	return &domain.UserMediaState{
		UserID:        row.UserID,
		ItemID:        row.ItemID,
		PositionTicks: row.PositionTicks,
		Played:        row.Played != 0,
		PlayCount:     int(row.PlayCount),
		IsFavorite:    row.IsFavorite != 0,
		LastPlayedAt:  fromNullTimePtr(row.LastPlayedAt),
	}
}
