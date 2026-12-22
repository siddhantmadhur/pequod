package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type displayPreferenceRepository struct {
	queries *Queries
}

func NewDisplayPreferenceRepository(db DBTX) repository.DisplayPreferenceRepository {
	return &displayPreferenceRepository{
		queries: New(db),
	}
}

func (r *displayPreferenceRepository) Upsert(ctx context.Context, pref *domain.DisplayPreference) error {
	data := pref.Data
	if data == "" {
		data = "{}"
	}
	updatedAt := pref.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	return r.queries.UpsertDisplayPreference(ctx, UpsertDisplayPreferenceParams{
		ID:        pref.ID,
		UserID:    pref.UserID,
		Client:    pref.Client,
		DataJson:  data,
		UpdatedAt: updatedAt,
	})
}

func (r *displayPreferenceRepository) Get(ctx context.Context, id string, userID int64, client string) (*domain.DisplayPreference, error) {
	row, err := r.queries.GetDisplayPreference(ctx, GetDisplayPreferenceParams{
		ID:     id,
		UserID: userID,
		Client: client,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &domain.DisplayPreference{
		ID:        row.ID,
		UserID:    row.UserID,
		Client:    row.Client,
		Data:      row.DataJson,
		UpdatedAt: row.UpdatedAt,
	}, nil
}
