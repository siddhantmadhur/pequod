package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type libraryRepository struct {
	queries *Queries
}

func NewLibraryRepository(db DBTX) repository.LibraryRepository {
	return &libraryRepository{
		queries: New(db),
	}
}

func (r *libraryRepository) Create(ctx context.Context, lib *domain.MediaLibrary) (*domain.MediaLibrary, error) {
	libUUID := lib.UUID
	if libUUID == "" {
		libUUID = domain.NewUUID()
	}
	createdAt := lib.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreateMediaLibrary(ctx, CreateMediaLibraryParams{
		Uuid:          libUUID,
		Name:          lib.Name,
		Description:   lib.Description,
		DevicePath:    lib.DevicePath,
		MediaType:     lib.MediaType,
		OwnerID:       lib.OwnerID,
		ScanEnabled:   boolToInt64(lib.ScanEnabled),
		LastScannedAt: toNullTimePtr(lib.LastScannedAt),
		CreatedAt:     createdAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainMediaLibrary(row), nil
}

func (r *libraryRepository) Update(ctx context.Context, lib *domain.MediaLibrary) error {
	return r.queries.UpdateMediaLibrary(ctx, UpdateMediaLibraryParams{
		Name:        lib.Name,
		Description: lib.Description,
		DevicePath:  lib.DevicePath,
		MediaType:   lib.MediaType,
		ScanEnabled: boolToInt64(lib.ScanEnabled),
		ID:          lib.ID,
	})
}

func (r *libraryRepository) UpdateLastScanned(ctx context.Context, id int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.queries.UpdateMediaLibraryLastScanned(ctx, UpdateMediaLibraryLastScannedParams{
		LastScannedAt: sql.NullTime{Time: at, Valid: true},
		ID:            id,
	})
}

func (r *libraryRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteMediaLibrary(ctx, id)
}

func (r *libraryRepository) GetAll(ctx context.Context) ([]domain.MediaLibrary, error) {
	rows, err := r.queries.GetAllMediaLibraries(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]domain.MediaLibrary, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainMediaLibrary(row))
	}
	return res, nil
}

func (r *libraryRepository) GetByID(ctx context.Context, id int64) (*domain.MediaLibrary, error) {
	row, err := r.queries.GetMediaLibraryByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaLibrary(row), nil
}

func (r *libraryRepository) GetByUUID(ctx context.Context, uuid string) (*domain.MediaLibrary, error) {
	row, err := r.queries.GetMediaLibraryByUUID(ctx, uuid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainMediaLibrary(row), nil
}

func (r *libraryRepository) GetAccessibleByUser(ctx context.Context, userID int64, allLibraries bool) ([]domain.MediaLibrary, error) {
	if allLibraries {
		return r.GetAll(ctx)
	}
	rows, err := r.queries.GetAccessibleMediaLibrariesByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.MediaLibrary, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainMediaLibrary(row))
	}
	return res, nil
}

func toDomainMediaLibrary(row MediaLibrary) *domain.MediaLibrary {
	return &domain.MediaLibrary{
		ID:            row.ID,
		UUID:          row.Uuid,
		Name:          row.Name,
		Description:   row.Description,
		DevicePath:    row.DevicePath,
		MediaType:     row.MediaType,
		OwnerID:       row.OwnerID,
		ScanEnabled:   row.ScanEnabled != 0,
		LastScannedAt: fromNullTimePtr(row.LastScannedAt),
		CreatedAt:     row.CreatedAt,
	}
}
