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

type userRepository struct {
	db      DBTX
	queries *Queries
}

func NewUserRepository(db DBTX) repository.UserRepository {
	return &userRepository{
		db:      db,
		queries: New(db),
	}
}

func (r *userRepository) Create(ctx context.Context, user *domain.User) (*domain.User, error) {
	now := time.Now().UTC()
	userUUID := user.UUID
	if userUUID == "" {
		userUUID = domain.NewUUID()
	}
	createdAt := user.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	updatedAt := user.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}

	permBytes, err := json.Marshal(user.Permissions)
	if err != nil {
		return nil, err
	}

	row, err := r.queries.CreateUser(ctx, CreateUserParams{
		Uuid:            userUUID,
		Username:        user.Username,
		Email:           toNullString(user.Email),
		DisplayName:     toNullString(user.DisplayName),
		PasswordHash:    user.PasswordHash,
		Role:            int64(user.Role),
		IsApproved:      boolToInt64(user.IsApproved),
		IsDisabled:      boolToInt64(user.IsDisabled),
		AvatarUrl:       toNullString(user.AvatarURL),
		PermissionsJson: string(permBytes),
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
		LastLoginAt:     toNullTimePtr(user.LastLoginAt),
	})
	if err != nil {
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) Update(ctx context.Context, user *domain.User) error {
	updatedAt := user.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	permBytes, err := json.Marshal(user.Permissions)
	if err != nil {
		return err
	}

	return r.queries.UpdateUser(ctx, UpdateUserParams{
		Username:        user.Username,
		Email:           toNullString(user.Email),
		DisplayName:     toNullString(user.DisplayName),
		Role:            int64(user.Role),
		IsApproved:      boolToInt64(user.IsApproved),
		IsDisabled:      boolToInt64(user.IsDisabled),
		AvatarUrl:       toNullString(user.AvatarURL),
		PermissionsJson: string(permBytes),
		UpdatedAt:       updatedAt,
		ID:              user.ID,
	})
}

func (r *userRepository) UpdatePassword(ctx context.Context, id int64, passwordHash []byte) error {
	return r.queries.UpdateUserPassword(ctx, UpdateUserPasswordParams{
		PasswordHash: passwordHash,
		UpdatedAt:    time.Now().UTC(),
		ID:           id,
	})
}

func (r *userRepository) UpdateLastLogin(ctx context.Context, id int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.queries.UpdateUserLastLogin(ctx, UpdateUserLastLoginParams{
		LastLoginAt: sql.NullTime{Time: at, Valid: true},
		UpdatedAt:   time.Now().UTC(),
		ID:          id,
	})
}

func (r *userRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteUser(ctx, id)
}

func (r *userRepository) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	row, err := r.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	row, err := r.queries.GetUserByUUID(ctx, uuid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	row, err := r.queries.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	if email == "" {
		return nil, domain.ErrNotFound
	}
	row, err := r.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) GetAdmin(ctx context.Context) (*domain.User, error) {
	row, err := r.queries.GetAdminUser(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainUser(row), nil
}

func (r *userRepository) GetAll(ctx context.Context) ([]domain.User, error) {
	rows, err := r.queries.GetAllUsers(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]domain.User, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainUser(row))
	}
	return res, nil
}

func (r *userRepository) Count(ctx context.Context) (int64, error) {
	return r.queries.CountUsers(ctx)
}

func (r *userRepository) SetLibraryAccess(ctx context.Context, userID int64, libraryIDs []int64) error {
	if sqlDB, ok := r.db.(*sql.DB); ok {
		tx, err := sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		qtx := r.queries.WithTx(tx)
		if err := qtx.DeleteUserLibraryAccess(ctx, userID); err != nil {
			return err
		}
		for _, libID := range libraryIDs {
			if err := qtx.AddUserLibraryAccess(ctx, AddUserLibraryAccessParams{
				UserID:    userID,
				LibraryID: libID,
			}); err != nil {
				return err
			}
		}
		return tx.Commit()
	}

	if err := r.queries.DeleteUserLibraryAccess(ctx, userID); err != nil {
		return err
	}
	for _, libID := range libraryIDs {
		if err := r.queries.AddUserLibraryAccess(ctx, AddUserLibraryAccessParams{
			UserID:    userID,
			LibraryID: libID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *userRepository) GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error) {
	ids, err := r.queries.GetUserLibraryAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []int64{}, nil
	}
	return ids, nil
}

func toDomainUser(row User) *domain.User {
	var perms domain.UserPermissions
	if row.PermissionsJson != "" {
		_ = json.Unmarshal([]byte(row.PermissionsJson), &perms)
	}
	return &domain.User{
		ID:           row.ID,
		UUID:         row.Uuid,
		Username:     row.Username,
		Email:        fromNullString(row.Email),
		DisplayName:  fromNullString(row.DisplayName),
		PasswordHash: row.PasswordHash,
		Role:         int(row.Role),
		IsApproved:   row.IsApproved != 0,
		IsDisabled:   row.IsDisabled != 0,
		AvatarURL:    fromNullString(row.AvatarUrl),
		Permissions:  perms,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
		LastLoginAt:  fromNullTimePtr(row.LastLoginAt),
	}
}
