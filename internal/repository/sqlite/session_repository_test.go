package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
)

func setupTestDB(t *testing.T) (*sql.DB, func()) {
	t.Helper()
	db, err := InitDB(t.TempDir())
	if err != nil {
		t.Fatalf("failed to open test sqlite db: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	_, err = db.Exec(`
		INSERT INTO users (id, uuid, username, password_hash, role, is_approved, is_disabled, permissions_json, created_at, updated_at)
		VALUES
			(1, 'user1uuid00000000000000000000001', 'user1', X'68617368', 0, 1, 0, '{}', ?, ?),
			(2, 'user2uuid00000000000000000000002', 'user2', X'68617368', 1, 1, 0, '{}', ?, ?)
	`, now, now, now, now)
	if err != nil {
		_ = db.Close()
		t.Fatalf("failed to insert test users: %v", err)
	}

	cleanup := func() {
		_ = db.Close()
	}

	return db, cleanup
}

func TestSessionRepository_Lifecycle(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	repo := NewSessionRepository(db)
	appPassRepo := NewAppPasswordRepository(db)
	ctx := context.Background()

	now := time.Now().UTC().Truncate(time.Second)

	s1 := &domain.Session{
		ID:               "session-1",
		UserID:           1,
		SessionType:      domain.SessionTypePequod,
		AccessToken:      "access-1",
		RefreshToken:     "refresh-1",
		DeviceID:         "mac",
		DeviceName:       "MacBook Pro",
		ClientName:       "Pequod Web",
		ClientVersion:    "1.0",
		RemoteAddr:       "127.0.0.1",
		CreatedAt:        now,
		LastActivityAt:   now,
		AccessExpiresAt:  now.Add(20 * time.Minute),
		RefreshExpiresAt: now.Add(300 * time.Hour),
	}

	s2 := &domain.Session{
		ID:               "session-2",
		UserID:           1,
		SessionType:      domain.SessionTypePequod,
		AccessToken:      "access-2",
		RefreshToken:     "refresh-2",
		DeviceID:         "phone",
		DeviceName:       "iPhone",
		ClientName:       "Pequod Mobile",
		ClientVersion:    "1.0",
		CreatedAt:        now,
		LastActivityAt:   now,
		AccessExpiresAt:  now.Add(20 * time.Minute),
		RefreshExpiresAt: now.Add(-1 * time.Hour), // Expired
	}

	t.Run("create and retrieve session", func(t *testing.T) {
		if err := repo.Create(ctx, s1); err != nil {
			t.Fatalf("unexpected error creating session: %v", err)
		}

		retrieved, err := repo.GetByID(ctx, s1.ID)
		if err != nil {
			t.Fatalf("unexpected error fetching session: %v", err)
		}
		if retrieved.ID != s1.ID || retrieved.UserID != s1.UserID {
			t.Fatalf("retrieved session mismatch: got %+v, expected %+v", retrieved, s1)
		}
		if retrieved.ClientName != "Pequod Web" || retrieved.SessionType != domain.SessionTypePequod {
			t.Fatalf("unexpected session metadata: %+v", retrieved)
		}

		touched := now.Add(5 * time.Minute)
		if err := repo.TouchActivity(ctx, s1.ID, touched); err != nil {
			t.Fatalf("TouchActivity failed: %v", err)
		}
		retrieved, _ = repo.GetByID(ctx, s1.ID)
		if !retrieved.LastActivityAt.Equal(touched) {
			t.Fatalf("expected LastActivityAt %v, got %v", touched, retrieved.LastActivityAt)
		}
	})

	t.Run("delete session by ID", func(t *testing.T) {
		if err := repo.Delete(ctx, s1.ID); err != nil {
			t.Fatalf("unexpected error deleting session: %v", err)
		}

		_, err := repo.GetByID(ctx, s1.ID)
		if err != domain.ErrNotFound {
			t.Fatalf("expected ErrNotFound after deleting session, got %v", err)
		}
	})

	t.Run("delete sessions by user ID", func(t *testing.T) {
		_ = repo.Create(ctx, s1)
		_ = repo.Create(ctx, s2)

		byUser, err := repo.GetByUserID(ctx, 1)
		if err != nil || len(byUser) != 2 {
			t.Fatalf("expected 2 sessions for user 1, got %d, err=%v", len(byUser), err)
		}

		if err := repo.DeleteByUserID(ctx, 1); err != nil {
			t.Fatalf("unexpected error deleting by user ID: %v", err)
		}

		if _, err := repo.GetByID(ctx, s1.ID); err != domain.ErrNotFound {
			t.Fatalf("expected ErrNotFound for s1 after user deletion, got %v", err)
		}
		if _, err := repo.GetByID(ctx, s2.ID); err != domain.ErrNotFound {
			t.Fatalf("expected ErrNotFound for s2 after user deletion, got %v", err)
		}
	})

	t.Run("delete expired sessions", func(t *testing.T) {
		_ = repo.Create(ctx, s1) // not expired
		_ = repo.Create(ctx, s2) // expired 1 hour ago

		if err := repo.DeleteExpired(ctx, now); err != nil {
			t.Fatalf("unexpected error deleting expired sessions: %v", err)
		}

		active, err := repo.GetByID(ctx, s1.ID)
		if err != nil || active == nil {
			t.Fatalf("expected active session s1 to remain, got err: %v", err)
		}

		if _, err := repo.GetByID(ctx, s2.ID); err != domain.ErrNotFound {
			t.Fatalf("expected expired session s2 to be deleted, got %v", err)
		}
	})

	t.Run("jellyfin session token hash and app password cascade", func(t *testing.T) {
		ap, err := appPassRepo.Create(ctx, &domain.JellyfinAppPassword{
			UserID:       1,
			Name:         "Living Room TV",
			PasswordHash: []byte("bcrypt-hash"),
		})
		if err != nil {
			t.Fatalf("create app password failed: %v", err)
		}

		jfSession := &domain.Session{
			ID:               "jf-sess-1",
			UserID:           1,
			SessionType:      domain.SessionTypeJellyfin,
			AppPasswordID:    &ap.ID,
			TokenHash:        "sha256-token-hash-1",
			DeviceID:         "apple-tv",
			DeviceName:       "Apple TV",
			ClientName:       "Infuse",
			ClientVersion:    "7.0",
			CreatedAt:        now,
			LastActivityAt:   now,
			AccessExpiresAt:  now.Add(24 * time.Hour),
			RefreshExpiresAt: now.Add(365 * 24 * time.Hour),
		}
		if err := repo.Create(ctx, jfSession); err != nil {
			t.Fatalf("create jellyfin session failed: %v", err)
		}

		got, err := repo.GetByTokenHash(ctx, "sha256-token-hash-1")
		if err != nil {
			t.Fatalf("GetByTokenHash failed: %v", err)
		}
		if got.AppPasswordID == nil || *got.AppPasswordID != ap.ID {
			t.Fatalf("expected AppPasswordID %d, got %+v", ap.ID, got.AppPasswordID)
		}

		activeJF, err := repo.GetActiveJellyfinSessions(ctx)
		if err != nil || len(activeJF) != 1 {
			t.Fatalf("expected 1 active jellyfin session, got %d, err=%v", len(activeJF), err)
		}

		if err := repo.DeleteByAppPasswordID(ctx, ap.ID); err != nil {
			t.Fatalf("DeleteByAppPasswordID failed: %v", err)
		}
		if _, err := repo.GetByTokenHash(ctx, "sha256-token-hash-1"); err != domain.ErrNotFound {
			t.Fatalf("expected ErrNotFound after DeleteByAppPasswordID, got %v", err)
		}

		// Also verify ON DELETE CASCADE when deleting app password directly.
		jfSession2 := &domain.Session{
			ID:               "jf-sess-2",
			UserID:           1,
			SessionType:      domain.SessionTypeJellyfin,
			AppPasswordID:    &ap.ID,
			TokenHash:        "sha256-token-hash-2",
			CreatedAt:        now,
			LastActivityAt:   now,
			AccessExpiresAt:  now.Add(24 * time.Hour),
			RefreshExpiresAt: now.Add(365 * 24 * time.Hour),
		}
		if err := repo.Create(ctx, jfSession2); err != nil {
			t.Fatalf("create jfSession2 failed: %v", err)
		}
		if err := appPassRepo.Delete(ctx, ap.ID); err != nil {
			t.Fatalf("delete app password failed: %v", err)
		}
		if _, err := repo.GetByID(ctx, "jf-sess-2"); err != domain.ErrNotFound {
			t.Fatalf("expected ON DELETE CASCADE to remove jf-sess-2, got %v", err)
		}
	})
}
