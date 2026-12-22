package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type appPasswordRepository struct {
	queries *Queries
}

func NewAppPasswordRepository(db DBTX) repository.AppPasswordRepository {
	return &appPasswordRepository{
		queries: New(db),
	}
}

func (r *appPasswordRepository) Create(ctx context.Context, ap *domain.JellyfinAppPassword) (*domain.JellyfinAppPassword, error) {
	apUUID := ap.UUID
	if apUUID == "" {
		apUUID = domain.NewUUID()
	}
	createdAt := ap.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreateAppPassword(ctx, CreateAppPasswordParams{
		Uuid:         apUUID,
		UserID:       ap.UserID,
		Name:         ap.Name,
		PasswordHash: ap.PasswordHash,
		LastUsedAt:   toNullTimePtr(ap.LastUsedAt),
		CreatedAt:    createdAt,
		RevokedAt:    toNullTimePtr(ap.RevokedAt),
	})
	if err != nil {
		return nil, err
	}
	return toDomainAppPassword(row), nil
}

func (r *appPasswordRepository) GetByID(ctx context.Context, id int64) (*domain.JellyfinAppPassword, error) {
	row, err := r.queries.GetAppPasswordByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainAppPassword(row), nil
}

func (r *appPasswordRepository) GetByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	rows, err := r.queries.GetAppPasswordsByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.JellyfinAppPassword, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainAppPassword(row))
	}
	return res, nil
}

func (r *appPasswordRepository) GetActiveByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	rows, err := r.queries.GetActiveAppPasswordsByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.JellyfinAppPassword, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainAppPassword(row))
	}
	return res, nil
}

func (r *appPasswordRepository) UpdateLastUsed(ctx context.Context, id int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.queries.UpdateAppPasswordLastUsed(ctx, UpdateAppPasswordLastUsedParams{
		LastUsedAt: sql.NullTime{Time: at, Valid: true},
		ID:         id,
	})
}

func (r *appPasswordRepository) Revoke(ctx context.Context, id int64, revokedAt time.Time) error {
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	return r.queries.RevokeAppPassword(ctx, RevokeAppPasswordParams{
		RevokedAt: sql.NullTime{Time: revokedAt, Valid: true},
		ID:        id,
	})
}

func (r *appPasswordRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteAppPassword(ctx, id)
}

func toDomainAppPassword(row JellyfinAppPassword) *domain.JellyfinAppPassword {
	return &domain.JellyfinAppPassword{
		ID:           row.ID,
		UUID:         row.Uuid,
		UserID:       row.UserID,
		Name:         row.Name,
		PasswordHash: row.PasswordHash,
		LastUsedAt:   fromNullTimePtr(row.LastUsedAt),
		CreatedAt:    row.CreatedAt,
		RevokedAt:    fromNullTimePtr(row.RevokedAt),
	}
}
