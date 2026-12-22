package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type oauthRepository struct {
	queries *Queries
}

func NewOAuthRepository(db DBTX) repository.OAuthRepository {
	return &oauthRepository{
		queries: New(db),
	}
}

func (r *oauthRepository) Create(ctx context.Context, identity *domain.OAuthIdentity) (*domain.OAuthIdentity, error) {
	createdAt := identity.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreateOAuthIdentity(ctx, CreateOAuthIdentityParams{
		UserID:         identity.UserID,
		Provider:       identity.Provider,
		ProviderUserID: identity.ProviderUserID,
		Email:          toNullString(identity.Email),
		DisplayName:    toNullString(identity.DisplayName),
		AvatarUrl:      toNullString(identity.AvatarURL),
		CreatedAt:      createdAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainOAuthIdentity(row), nil
}

func (r *oauthRepository) GetByProviderUser(ctx context.Context, provider, providerUserID string) (*domain.OAuthIdentity, error) {
	row, err := r.queries.GetOAuthByProviderUser(ctx, GetOAuthByProviderUserParams{
		Provider:       provider,
		ProviderUserID: providerUserID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainOAuthIdentity(row), nil
}

func (r *oauthRepository) GetByUserID(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error) {
	rows, err := r.queries.GetOAuthByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.OAuthIdentity, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainOAuthIdentity(row))
	}
	return res, nil
}

func (r *oauthRepository) DeleteByUserAndProvider(ctx context.Context, userID int64, provider string) error {
	return r.queries.DeleteOAuthByUserAndProvider(ctx, DeleteOAuthByUserAndProviderParams{
		UserID:   userID,
		Provider: provider,
	})
}

func toDomainOAuthIdentity(row OauthIdentity) *domain.OAuthIdentity {
	return &domain.OAuthIdentity{
		ID:             row.ID,
		UserID:         row.UserID,
		Provider:       row.Provider,
		ProviderUserID: row.ProviderUserID,
		Email:          fromNullString(row.Email),
		DisplayName:    fromNullString(row.DisplayName),
		AvatarURL:      fromNullString(row.AvatarUrl),
		CreatedAt:      row.CreatedAt,
	}
}
