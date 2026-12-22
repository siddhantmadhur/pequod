package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type collectionRepository struct {
	db      DBTX
	queries *Queries
}

func NewCollectionRepository(db DBTX) repository.CollectionRepository {
	return &collectionRepository{
		db:      db,
		queries: New(db),
	}
}

func (r *collectionRepository) Create(ctx context.Context, col *domain.Collection) (*domain.Collection, error) {
	colUUID := col.UUID
	if colUUID == "" {
		colUUID = domain.NewUUID()
	}
	createdAt := col.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreateCollection(ctx, CreateCollectionParams{
		Uuid:      colUUID,
		Name:      col.Name,
		Overview:  toNullString(col.Overview),
		CreatedBy: col.CreatedBy,
		CreatedAt: createdAt,
	})
	if err != nil {
		return nil, err
	}
	return toDomainCollection(row), nil
}

func (r *collectionRepository) GetByID(ctx context.Context, id int64) (*domain.Collection, error) {
	row, err := r.queries.GetCollectionByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainCollection(row), nil
}

func (r *collectionRepository) GetByUUID(ctx context.Context, uuid string) (*domain.Collection, error) {
	row, err := r.queries.GetCollectionByUUID(ctx, uuid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainCollection(row), nil
}

func (r *collectionRepository) GetAll(ctx context.Context) ([]domain.Collection, error) {
	rows, err := r.queries.GetAllCollections(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Collection, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainCollection(row))
	}
	return res, nil
}

func (r *collectionRepository) Delete(ctx context.Context, id int64) error {
	return r.queries.DeleteCollection(ctx, id)
}

func (r *collectionRepository) AddItems(ctx context.Context, collectionID int64, itemIDs []int64) error {
	if len(itemIDs) == 0 {
		return nil
	}

	addWith := func(q *Queries) error {
		maxOrder, err := q.GetCollectionMaxSortOrder(ctx, collectionID)
		if err != nil {
			return err
		}
		nextOrder := maxOrder + 1
		for _, itemID := range itemIDs {
			if err := q.AddCollectionItem(ctx, AddCollectionItemParams{
				CollectionID: collectionID,
				ItemID:       itemID,
				SortOrder:    nextOrder,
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

func (r *collectionRepository) RemoveItems(ctx context.Context, collectionID int64, itemIDs []int64) error {
	if len(itemIDs) == 0 {
		return nil
	}
	return r.queries.RemoveCollectionItems(ctx, RemoveCollectionItemsParams{
		CollectionID: collectionID,
		ItemIds:      itemIDs,
	})
}

func (r *collectionRepository) GetItems(ctx context.Context, collectionID int64) ([]domain.MediaItem, error) {
	rows, err := r.queries.GetCollectionItems(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	return toDomainMediaItems(rows), nil
}

func toDomainCollection(row Collection) *domain.Collection {
	return &domain.Collection{
		ID:        row.ID,
		UUID:      row.Uuid,
		Name:      row.Name,
		Overview:  fromNullString(row.Overview),
		CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt,
	}
}
