package services

import (
	"context"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type ActivityService interface {
	Log(ctx context.Context, userID *int64, eventType string, itemID *int64, message, severity, metadata string)
	ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error)
	StartPlayback(ctx context.Context, userID, itemID int64, clientName, deviceName, playMethod string) (int64, error)
	StopPlayback(ctx context.Context, historyID int64, durationSeconds int64) error
	GetUserHistory(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error)
	GetStats(ctx context.Context, days int) (*domain.PlaybackStats, error)
}

type activityService struct {
	repo repository.ActivityRepository
}

func NewActivityService(repo repository.ActivityRepository) ActivityService {
	return &activityService{
		repo: repo,
	}
}

func (s *activityService) Log(ctx context.Context, userID *int64, eventType string, itemID *int64, message, severity, metadata string) {
	if s.repo == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if severity == "" {
		severity = "info"
	}
	_ = s.repo.CreateLog(ctx, &domain.ActivityLog{
		UserID:    userID,
		EventType: eventType,
		ItemID:    itemID,
		Message:   message,
		Severity:  severity,
		Metadata:  metadata,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *activityService) ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	}
	return s.repo.ListLogs(ctx, offset, limit)
}

func (s *activityService) StartPlayback(ctx context.Context, userID, itemID int64, clientName, deviceName, playMethod string) (int64, error) {
	if playMethod == "" {
		playMethod = "DirectPlay"
	}
	hist, err := s.repo.CreatePlaybackHistory(ctx, &domain.PlaybackHistory{
		UserID:     userID,
		ItemID:     itemID,
		ClientName: clientName,
		DeviceName: deviceName,
		PlayMethod: playMethod,
		StartedAt:  time.Now().UTC(),
	})
	if err != nil {
		return 0, err
	}
	return hist.ID, nil
}

func (s *activityService) StopPlayback(ctx context.Context, historyID int64, durationSeconds int64) error {
	if durationSeconds < 0 {
		durationSeconds = 0
	}
	return s.repo.FinishPlaybackHistory(ctx, historyID, time.Now().UTC(), durationSeconds)
}

func (s *activityService) GetUserHistory(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	}
	return s.repo.GetPlaybackHistoryByUser(ctx, userID, offset, limit)
}

func (s *activityService) GetStats(ctx context.Context, days int) (*domain.PlaybackStats, error) {
	var since *time.Time
	if days > 0 {
		t := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		since = &t
	}
	return s.repo.GetPlaybackStats(ctx, since)
}
