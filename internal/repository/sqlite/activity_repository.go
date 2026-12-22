package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type activityRepository struct {
	queries *Queries
}

func NewActivityRepository(db DBTX) repository.ActivityRepository {
	return &activityRepository{
		queries: New(db),
	}
}

func (r *activityRepository) CreateLog(ctx context.Context, log *domain.ActivityLog) error {
	severity := log.Severity
	if severity == "" {
		severity = "info"
	}
	createdAt := log.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	row, err := r.queries.CreateActivityLog(ctx, CreateActivityLogParams{
		UserID:       toNullInt64Ptr(log.UserID),
		EventType:    log.EventType,
		ItemID:       toNullInt64Ptr(log.ItemID),
		Message:      log.Message,
		Severity:     severity,
		MetadataJson: toNullString(log.Metadata),
		CreatedAt:    createdAt,
	})
	if err != nil {
		return err
	}
	log.ID = row.ID
	log.Severity = row.Severity
	log.CreatedAt = row.CreatedAt
	return nil
}

func (r *activityRepository) ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	total, err := r.queries.CountActivityLogs(ctx)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []domain.ActivityLog{}, 0, nil
	}

	rows, err := r.queries.ListActivityLogs(ctx, ListActivityLogsParams{
		Limit:  int64(limit),
		Offset: int64(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]domain.ActivityLog, 0, len(rows))
	for _, row := range rows {
		res = append(res, domain.ActivityLog{
			ID:        row.ID,
			UserID:    fromNullInt64Ptr(row.UserID),
			Username:  row.Username,
			EventType: row.EventType,
			ItemID:    fromNullInt64Ptr(row.ItemID),
			Message:   row.Message,
			Severity:  row.Severity,
			Metadata:  fromNullString(row.MetadataJson),
			CreatedAt: row.CreatedAt,
		})
	}
	return res, total, nil
}

func (r *activityRepository) CreatePlaybackHistory(ctx context.Context, hist *domain.PlaybackHistory) (*domain.PlaybackHistory, error) {
	startedAt := hist.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	playMethod := hist.PlayMethod
	if playMethod == "" {
		playMethod = "DirectPlay"
	}

	row, err := r.queries.CreatePlaybackHistory(ctx, CreatePlaybackHistoryParams{
		UserID:          hist.UserID,
		ItemID:          hist.ItemID,
		ClientName:      hist.ClientName,
		DeviceName:      hist.DeviceName,
		PlayMethod:      playMethod,
		StartedAt:       startedAt,
		EndedAt:         toNullTimePtr(hist.EndedAt),
		DurationSeconds: hist.DurationSeconds,
	})
	if err != nil {
		return nil, err
	}
	return &domain.PlaybackHistory{
		ID:              row.ID,
		UserID:          row.UserID,
		ItemID:          row.ItemID,
		ClientName:      row.ClientName,
		DeviceName:      row.DeviceName,
		PlayMethod:      row.PlayMethod,
		StartedAt:       row.StartedAt,
		EndedAt:         fromNullTimePtr(row.EndedAt),
		DurationSeconds: row.DurationSeconds,
	}, nil
}

func (r *activityRepository) FinishPlaybackHistory(ctx context.Context, id int64, endedAt time.Time, durationSeconds int64) error {
	if endedAt.IsZero() {
		endedAt = time.Now().UTC()
	}
	return r.queries.FinishPlaybackHistory(ctx, FinishPlaybackHistoryParams{
		EndedAt:         sql.NullTime{Time: endedAt, Valid: true},
		DurationSeconds: durationSeconds,
		ID:              id,
	})
}

func (r *activityRepository) GetPlaybackHistoryByUser(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	total, err := r.queries.CountPlaybackHistoryByUser(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []domain.PlaybackHistory{}, 0, nil
	}

	rows, err := r.queries.GetPlaybackHistoryByUser(ctx, GetPlaybackHistoryByUserParams{
		UserID: userID,
		Limit:  int64(limit),
		Offset: int64(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]domain.PlaybackHistory, 0, len(rows))
	for _, row := range rows {
		res = append(res, domain.PlaybackHistory{
			ID:              row.ID,
			UserID:          row.UserID,
			Username:        row.Username,
			ItemID:          row.ItemID,
			ItemTitle:       row.ItemTitle,
			MediaType:       row.MediaType,
			ClientName:      row.ClientName,
			DeviceName:      row.DeviceName,
			PlayMethod:      row.PlayMethod,
			StartedAt:       row.StartedAt,
			EndedAt:         fromNullTimePtr(row.EndedAt),
			DurationSeconds: row.DurationSeconds,
		})
	}
	return res, total, nil
}

func (r *activityRepository) GetPlaybackStats(ctx context.Context, since *time.Time) (*domain.PlaybackStats, error) {
	stats := &domain.PlaybackStats{
		TopItems:    []domain.TopPlayedItem{},
		PlaysByUser: []domain.UserPlayStat{},
	}

	if since != nil {
		sumRow, err := r.queries.GetPlaybackSummarySince(ctx, *since)
		if err != nil {
			return nil, err
		}
		stats.TotalPlays = sumRow.TotalPlays
		stats.TotalWatchSeconds = sumRow.TotalWatchSeconds
		stats.ActiveUsers = sumRow.ActiveUsers

		topRows, err := r.queries.GetTopPlayedItemsSince(ctx, *since)
		if err != nil {
			return nil, err
		}
		for _, r := range topRows {
			stats.TopItems = append(stats.TopItems, domain.TopPlayedItem{
				ItemID:       r.ItemID,
				UUID:         r.Uuid,
				Title:        r.Title,
				MediaType:    r.MediaType,
				PlayCount:    r.PlayCount,
				TotalSeconds: r.TotalSeconds,
			})
		}

		userRows, err := r.queries.GetPlaysByUserSince(ctx, *since)
		if err != nil {
			return nil, err
		}
		for _, r := range userRows {
			stats.PlaysByUser = append(stats.PlaysByUser, domain.UserPlayStat{
				UserID:       r.UserID,
				Username:     r.Username,
				PlayCount:    r.PlayCount,
				TotalSeconds: r.TotalSeconds,
			})
		}
		return stats, nil
	}

	sumRow, err := r.queries.GetPlaybackSummaryAll(ctx)
	if err != nil {
		return nil, err
	}
	stats.TotalPlays = sumRow.TotalPlays
	stats.TotalWatchSeconds = sumRow.TotalWatchSeconds
	stats.ActiveUsers = sumRow.ActiveUsers

	topRows, err := r.queries.GetTopPlayedItemsAll(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range topRows {
		stats.TopItems = append(stats.TopItems, domain.TopPlayedItem{
			ItemID:       r.ItemID,
			UUID:         r.Uuid,
			Title:        r.Title,
			MediaType:    r.MediaType,
			PlayCount:    r.PlayCount,
			TotalSeconds: r.TotalSeconds,
		})
	}

	userRows, err := r.queries.GetPlaysByUserAll(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range userRows {
		stats.PlaysByUser = append(stats.PlaysByUser, domain.UserPlayStat{
			UserID:       r.UserID,
			Username:     r.Username,
			PlayCount:    r.PlayCount,
			TotalSeconds: r.TotalSeconds,
		})
	}
	return stats, nil
}
