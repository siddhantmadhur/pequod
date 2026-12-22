package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type sessionRepository struct {
	queries *Queries
}

func NewSessionRepository(db DBTX) repository.SessionRepository {
	return &sessionRepository{
		queries: New(db),
	}
}

func (r *sessionRepository) Create(ctx context.Context, session *domain.Session) error {
	sessionType := session.SessionType
	if sessionType == "" {
		sessionType = domain.SessionTypePequod
	}
	createdAt := session.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	lastActivity := session.LastActivityAt
	if lastActivity.IsZero() {
		lastActivity = createdAt
	}
	id := session.ID
	if id == "" {
		id = domain.NewUUID()
	}

	s, err := r.queries.CreateSession(ctx, CreateSessionParams{
		ID:               id,
		UserID:           session.UserID,
		SessionType:      sessionType,
		AppPasswordID:    toNullInt64Ptr(session.AppPasswordID),
		TokenHash:        toNullString(session.TokenHash),
		AccessToken:      session.AccessToken,
		RefreshToken:     session.RefreshToken,
		DeviceID:         session.DeviceID,
		DeviceName:       session.DeviceName,
		ClientName:       session.ClientName,
		ClientVersion:    session.ClientVersion,
		RemoteAddr:       session.RemoteAddr,
		CreatedAt:        createdAt,
		LastActivityAt:   lastActivity,
		AccessExpiresAt:  session.AccessExpiresAt,
		RefreshExpiresAt: session.RefreshExpiresAt,
	})
	if err != nil {
		return err
	}
	session.ID = s.ID
	session.SessionType = s.SessionType
	session.CreatedAt = s.CreatedAt
	session.LastActivityAt = s.LastActivityAt
	return nil
}

func (r *sessionRepository) GetByID(ctx context.Context, id string) (*domain.Session, error) {
	s, err := r.queries.GetSessionByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainSession(s), nil
}

func (r *sessionRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, error) {
	if tokenHash == "" {
		return nil, domain.ErrNotFound
	}
	s, err := r.queries.GetSessionByTokenHash(ctx, sql.NullString{String: tokenHash, Valid: true})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return toDomainSession(s), nil
}

func (r *sessionRepository) GetByUserID(ctx context.Context, userID int64) ([]domain.Session, error) {
	rows, err := r.queries.GetSessionsByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Session, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainSession(row))
	}
	return res, nil
}

func (r *sessionRepository) GetActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error) {
	rows, err := r.queries.GetActiveJellyfinSessions(ctx, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	res := make([]domain.Session, 0, len(rows))
	for _, row := range rows {
		res = append(res, *toDomainSession(row))
	}
	return res, nil
}

func (r *sessionRepository) TouchActivity(ctx context.Context, id string, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.queries.TouchSessionActivity(ctx, TouchSessionActivityParams{
		LastActivityAt: at,
		ID:             id,
	})
}

func (r *sessionRepository) Delete(ctx context.Context, id string) error {
	return r.queries.DeleteSession(ctx, id)
}

func (r *sessionRepository) DeleteByUserID(ctx context.Context, userID int64) error {
	return r.queries.DeleteSessionsByUserID(ctx, userID)
}

func (r *sessionRepository) DeleteByAppPasswordID(ctx context.Context, appPasswordID int64) error {
	return r.queries.DeleteSessionsByAppPasswordID(ctx, sql.NullInt64{Int64: appPasswordID, Valid: true})
}

func (r *sessionRepository) DeleteExpired(ctx context.Context, before time.Time) error {
	return r.queries.DeleteExpiredSessions(ctx, before)
}

func toDomainSession(s Session) *domain.Session {
	return &domain.Session{
		ID:               s.ID,
		UserID:           s.UserID,
		SessionType:      s.SessionType,
		AppPasswordID:    fromNullInt64Ptr(s.AppPasswordID),
		TokenHash:        fromNullString(s.TokenHash),
		AccessToken:      s.AccessToken,
		RefreshToken:     s.RefreshToken,
		DeviceID:         s.DeviceID,
		DeviceName:       s.DeviceName,
		ClientName:       s.ClientName,
		ClientVersion:    s.ClientVersion,
		RemoteAddr:       s.RemoteAddr,
		CreatedAt:        s.CreatedAt,
		LastActivityAt:   s.LastActivityAt,
		AccessExpiresAt:  s.AccessExpiresAt,
		RefreshExpiresAt: s.RefreshExpiresAt,
	}
}
