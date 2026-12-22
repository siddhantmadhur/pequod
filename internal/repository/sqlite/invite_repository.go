package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type inviteRepository struct {
	queries *Queries
}

func NewInviteRepository(db DBTX) repository.InviteRepository {
	return &inviteRepository{
		queries: New(db),
	}
}

func (r *inviteRepository) Create(ctx context.Context, invite *domain.Invite) (*domain.Invite, error) {
	createdAt := invite.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	token := invite.Token
	if token == "" {
		token = domain.NewUUID()
	}

	permBytes, err := json.Marshal(invite.Permissions)
	if err != nil {
		return nil, err
	}

	libIDs := invite.LibraryIDs
	if libIDs == nil {
		libIDs = []int64{}
	}
	libBytes, err := json.Marshal(libIDs)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.CreateInvite(ctx, CreateInviteParams{
		Token:           token,
		Email:           toNullString(invite.Email),
		CreatedBy:       invite.CreatedBy,
		Role:            int64(invite.Role),
		PermissionsJson: string(permBytes),
		LibraryIdsJson:  string(libBytes),
		MaxUses:         int64(invite.MaxUses),
		UseCount:        int64(invite.UseCount),
		ExpiresAt:       toNullTimePtr(invite.ExpiresAt),
		CreatedAt:       createdAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainInvite(row), nil
}

func (r *inviteRepository) GetByToken(ctx context.Context, token string) (*domain.Invite, error) {
	row, err := r.queries.GetInviteByToken(ctx, token)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainInvite(row), nil
}

func (r *inviteRepository) GetByID(ctx context.Context, id int64) (*domain.Invite, error) {
	row, err := r.queries.GetInviteByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainInvite(row), nil
}

func (r *inviteRepository) GetAll(ctx context.Context) ([]domain.Invite, error) {
	rows, err := r.queries.GetAllInvites(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Invite, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainInvite(row))
	}
	return res, nil
}

func (r *inviteRepository) IncrementUseCount(ctx context.Context, id int64) error {
	affected, err := r.queries.IncrementInviteUseCount(ctx, id)
	if err != nil {
		return err
	}
	if affected != 1 {
		return domain.ErrInviteExpired
	}
	return nil
}

func (r *inviteRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteInvite(ctx, id)
}

func toDomainInvite(row Invite) *domain.Invite {
	var perms domain.UserPermissions
	if row.PermissionsJson != "" {
		_ = json.Unmarshal([]byte(row.PermissionsJson), &perms)
	}
	libIDs := []int64{}
	if row.LibraryIdsJson != "" {
		_ = json.Unmarshal([]byte(row.LibraryIdsJson), &libIDs)
	}
	if libIDs == nil {
		libIDs = []int64{}
	}
	return &domain.Invite{
		ID:          row.ID,
		Token:       row.Token,
		Email:       fromNullString(row.Email),
		CreatedBy:   row.CreatedBy,
		Role:        int(row.Role),
		Permissions: perms,
		LibraryIDs:  libIDs,
		MaxUses:     int(row.MaxUses),
		UseCount:    int(row.UseCount),
		ExpiresAt:   fromNullTimePtr(row.ExpiresAt),
		CreatedAt:   row.CreatedAt,
	}
}
