package services_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/services"
	"golang.org/x/crypto/bcrypt"
)

// --- Thread-safe Worker D Mocks (prefix mockD...) ---

type mockDUserRepo struct {
	mu       sync.Mutex
	nextID   int64
	users    map[int64]*domain.User
	libACL   map[int64][]int64
}

func newMockDUserRepo() *mockDUserRepo {
	return &mockDUserRepo{
		nextID: 1,
		users:  make(map[int64]*domain.User),
		libACL: make(map[int64][]int64),
	}
}

func cloneDUser(u *domain.User) *domain.User {
	if u == nil {
		return nil
	}
	cp := *u
	if u.PasswordHash != nil {
		cp.PasswordHash = append([]byte(nil), u.PasswordHash...)
	}
	return &cp
}

func (m *mockDUserRepo) Create(ctx context.Context, user *domain.User) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.users {
		if existing.Username == user.Username {
			return nil, domain.ErrUserAlreadyExists
		}
	}
	cp := cloneDUser(user)
	if cp.ID == 0 {
		cp.ID = m.nextID
		m.nextID++
	} else if cp.ID >= m.nextID {
		m.nextID = cp.ID + 1
	}
	if cp.UUID == "" {
		cp.UUID = domain.NewUUID()
	}
	m.users[cp.ID] = cp
	return cloneDUser(cp), nil
}

func (m *mockDUserRepo) Update(ctx context.Context, user *domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[user.ID]; !ok {
		return domain.ErrNotFound
	}
	m.users[user.ID] = cloneDUser(user)
	return nil
}

func (m *mockDUserRepo) UpdatePassword(ctx context.Context, id int64, passwordHash []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = append([]byte(nil), passwordHash...)
	u.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *mockDUserRepo) UpdateLastLogin(ctx context.Context, id int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return domain.ErrNotFound
	}
	t := at
	u.LastLoginAt = &t
	return nil
}

func (m *mockDUserRepo) Delete(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[id]; !ok {
		return domain.ErrNotFound
	}
	delete(m.users, id)
	delete(m.libACL, id)
	return nil
}

func (m *mockDUserRepo) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return cloneDUser(u), nil
}

func (m *mockDUserRepo) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.UUID == uuid {
			return cloneDUser(u), nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDUserRepo) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Username == username {
			return cloneDUser(u), nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDUserRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Email != "" && u.Email == email {
			return cloneDUser(u), nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDUserRepo) GetAdmin(ctx context.Context) (*domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Role == domain.RoleAdmin {
			return cloneDUser(u), nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDUserRepo) GetAll(ctx context.Context) ([]domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make([]domain.User, 0, len(m.users))
	for _, u := range m.users {
		res = append(res, *cloneDUser(u))
	}
	return res, nil
}

func (m *mockDUserRepo) Count(ctx context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return int64(len(m.users)), nil
}

func (m *mockDUserRepo) SetLibraryAccess(ctx context.Context, userID int64, libraryIDs []int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := append([]int64(nil), libraryIDs...)
	m.libACL[userID] = cp
	return nil
}

func (m *mockDUserRepo) GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := m.libACL[userID]
	if ids == nil {
		return []int64{}, nil
	}
	return append([]int64(nil), ids...), nil
}

type mockDSessionRepo struct {
	mu       sync.Mutex
	sessions map[string]*domain.Session
}

func newMockDSessionRepo() *mockDSessionRepo {
	return &mockDSessionRepo{
		sessions: make(map[string]*domain.Session),
	}
}

func (m *mockDSessionRepo) Create(ctx context.Context, s *domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	m.sessions[s.ID] = &cp
	return nil
}

func (m *mockDSessionRepo) GetByID(ctx context.Context, id string) (*domain.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (m *mockDSessionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.TokenHash == tokenHash && tokenHash != "" {
			cp := *s
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDSessionRepo) GetByUserID(ctx context.Context, userID int64) ([]domain.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []domain.Session
	for _, s := range m.sessions {
		if s.UserID == userID {
			res = append(res, *s)
		}
	}
	return res, nil
}

func (m *mockDSessionRepo) GetActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	var res []domain.Session
	for _, s := range m.sessions {
		if s.SessionType == domain.SessionTypeJellyfin && s.RefreshExpiresAt.After(now) {
			res = append(res, *s)
		}
	}
	return res, nil
}

func (m *mockDSessionRepo) TouchActivity(ctx context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return domain.ErrNotFound
	}
	s.LastActivityAt = at
	return nil
}

func (m *mockDSessionRepo) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
	return nil
}

func (m *mockDSessionRepo) DeleteByUserID(ctx context.Context, userID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.UserID == userID {
			delete(m.sessions, id)
		}
	}
	return nil
}

func (m *mockDSessionRepo) DeleteByAppPasswordID(ctx context.Context, appPasswordID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.AppPasswordID != nil && *s.AppPasswordID == appPasswordID {
			delete(m.sessions, id)
		}
	}
	return nil
}

func (m *mockDSessionRepo) DeleteExpired(ctx context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.RefreshExpiresAt.Before(before) {
			delete(m.sessions, id)
		}
	}
	return nil
}

type mockDAppPassRepo struct {
	mu     sync.Mutex
	nextID int64
	items  map[int64]*domain.JellyfinAppPassword
}

func newMockDAppPassRepo() *mockDAppPassRepo {
	return &mockDAppPassRepo{
		nextID: 1,
		items:  make(map[int64]*domain.JellyfinAppPassword),
	}
}

func (m *mockDAppPassRepo) Create(ctx context.Context, ap *domain.JellyfinAppPassword) (*domain.JellyfinAppPassword, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *ap
	cp.ID = m.nextID
	m.nextID++
	if cp.UUID == "" {
		cp.UUID = domain.NewUUID()
	}
	m.items[cp.ID] = &cp
	out := cp
	return &out, nil
}

func (m *mockDAppPassRepo) GetByID(ctx context.Context, id int64) (*domain.JellyfinAppPassword, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ap, ok := m.items[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *ap
	return &cp, nil
}

func (m *mockDAppPassRepo) GetByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []domain.JellyfinAppPassword
	for _, ap := range m.items {
		if ap.UserID == userID {
			res = append(res, *ap)
		}
	}
	return res, nil
}

func (m *mockDAppPassRepo) GetActiveByUserID(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []domain.JellyfinAppPassword
	for _, ap := range m.items {
		if ap.UserID == userID && ap.RevokedAt == nil {
			res = append(res, *ap)
		}
	}
	return res, nil
}

func (m *mockDAppPassRepo) UpdateLastUsed(ctx context.Context, id int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ap, ok := m.items[id]
	if !ok {
		return domain.ErrNotFound
	}
	t := at
	ap.LastUsedAt = &t
	return nil
}

func (m *mockDAppPassRepo) Revoke(ctx context.Context, id int64, revokedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ap, ok := m.items[id]
	if !ok {
		return domain.ErrNotFound
	}
	t := revokedAt
	ap.RevokedAt = &t
	return nil
}

func (m *mockDAppPassRepo) Delete(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, id)
	return nil
}

type mockDInviteRepo struct {
	mu      sync.Mutex
	nextID  int64
	invites map[int64]*domain.Invite
}

func newMockDInviteRepo() *mockDInviteRepo {
	return &mockDInviteRepo{
		nextID:  1,
		invites: make(map[int64]*domain.Invite),
	}
}

func (m *mockDInviteRepo) Create(ctx context.Context, invite *domain.Invite) (*domain.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *invite
	cp.ID = m.nextID
	m.nextID++
	if cp.Token == "" {
		cp.Token = domain.NewUUID()
	}
	m.invites[cp.ID] = &cp
	out := cp
	return &out, nil
}

func (m *mockDInviteRepo) GetByToken(ctx context.Context, token string) (*domain.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, inv := range m.invites {
		if inv.Token == token {
			cp := *inv
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (m *mockDInviteRepo) GetByID(ctx context.Context, id int64) (*domain.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	cp := *inv
	return &cp, nil
}

func (m *mockDInviteRepo) GetAll(ctx context.Context) ([]domain.Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []domain.Invite
	for _, inv := range m.invites {
		res = append(res, *inv)
	}
	return res, nil
}

func (m *mockDInviteRepo) IncrementUseCount(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[id]
	if !ok {
		return domain.ErrNotFound
	}
	if inv.MaxUses > 0 && inv.UseCount >= inv.MaxUses {
		return domain.ErrInviteExpired
	}
	inv.UseCount++
	return nil
}

func (m *mockDInviteRepo) Delete(ctx context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.invites, id)
	return nil
}

type mockDActivityRepo struct {
	mu      sync.Mutex
	logs    []domain.ActivityLog
	history []*domain.PlaybackHistory
	nextID  int64
}

func newMockDActivityRepo() *mockDActivityRepo {
	return &mockDActivityRepo{nextID: 1}
}

func (m *mockDActivityRepo) CreateLog(ctx context.Context, log *domain.ActivityLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *log
	cp.ID = int64(len(m.logs) + 1)
	m.logs = append(m.logs, cp)
	return nil
}

func (m *mockDActivityRepo) ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := int64(len(m.logs))
	if offset >= len(m.logs) {
		return []domain.ActivityLog{}, total, nil
	}
	end := offset + limit
	if end > len(m.logs) {
		end = len(m.logs)
	}
	res := append([]domain.ActivityLog(nil), m.logs[offset:end]...)
	return res, total, nil
}

func (m *mockDActivityRepo) CreatePlaybackHistory(ctx context.Context, hist *domain.PlaybackHistory) (*domain.PlaybackHistory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *hist
	cp.ID = m.nextID
	m.nextID++
	m.history = append(m.history, &cp)
	out := cp
	return &out, nil
}

func (m *mockDActivityRepo) FinishPlaybackHistory(ctx context.Context, id int64, endedAt time.Time, durationSeconds int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range m.history {
		if h.ID == id {
			t := endedAt
			h.EndedAt = &t
			h.DurationSeconds = durationSeconds
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *mockDActivityRepo) GetPlaybackHistoryByUser(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var filtered []domain.PlaybackHistory
	for _, h := range m.history {
		if h.UserID == userID {
			filtered = append(filtered, *h)
		}
	}
	total := int64(len(filtered))
	if offset >= len(filtered) {
		return []domain.PlaybackHistory{}, total, nil
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	return filtered[offset:end], total, nil
}

func (m *mockDActivityRepo) GetPlaybackStats(ctx context.Context, since *time.Time) (*domain.PlaybackStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stats := &domain.PlaybackStats{
		TopItems:    []domain.TopPlayedItem{},
		PlaysByUser: []domain.UserPlayStat{},
	}
	users := make(map[int64]bool)
	for _, h := range m.history {
		if since != nil && h.StartedAt.Before(*since) {
			continue
		}
		stats.TotalPlays++
		stats.TotalWatchSeconds += h.DurationSeconds
		users[h.UserID] = true
	}
	stats.ActiveUsers = int64(len(users))
	return stats, nil
}

type testDAuthSetup struct {
	userRepo    *mockDUserRepo
	sessionRepo *mockDSessionRepo
	appPassRepo *mockDAppPassRepo
	inviteRepo  *mockDInviteRepo
	activitySvc services.ActivityService
	authService services.AuthService
	secretKey   string
}

func newTestDAuthSetup() *testDAuthSetup {
	secret := "test-secret-key-32-chars-long-abc"
	userRepo := newMockDUserRepo()
	sessionRepo := newMockDSessionRepo()
	appPassRepo := newMockDAppPassRepo()
	inviteRepo := newMockDInviteRepo()
	activitySvc := services.NewActivityService(newMockDActivityRepo())

	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
	_, _ = userRepo.Create(context.Background(), &domain.User{
		UUID:         domain.NewUUID(),
		Username:     "admin",
		Email:        "admin@example.com",
		PasswordHash: hashedPassword,
		Role:         domain.RoleAdmin,
		IsApproved:   true,
		IsDisabled:   false,
		Permissions:  domain.DefaultUserPermissions(),
	})

	authService := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, activitySvc, secret)

	return &testDAuthSetup{
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		appPassRepo: appPassRepo,
		inviteRepo:  inviteRepo,
		activitySvc: activitySvc,
		authService: authService,
		secretKey:   secret,
	}
}

// --- Unit Tests ---

func TestAuthService_Login(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	t.Run("successful login generates tokens and records session", func(t *testing.T) {
		tokens, err := setup.authService.Login(ctx, "admin", "password123", "desktop", "MacBook Pro", "Pequod Client", "1.0")
		if err != nil {
			t.Fatalf("unexpected login error: %v", err)
		}
		if tokens == nil || tokens.AccessToken == "" || tokens.RefreshToken == "" {
			t.Fatal("expected non-empty access and refresh tokens")
		}
		if len(setup.sessionRepo.sessions) != 1 {
			t.Fatalf("expected 1 session in repository, found %d", len(setup.sessionRepo.sessions))
		}
	})

	t.Run("login with non-existent user fails", func(t *testing.T) {
		_, err := setup.authService.Login(ctx, "ghost_user", "password123", "", "", "", "")
		if err != domain.ErrInvalidCredentials {
			t.Fatalf("expected ErrInvalidCredentials, got: %v", err)
		}
	})

	t.Run("login with incorrect password fails", func(t *testing.T) {
		_, err := setup.authService.Login(ctx, "admin", "wrong_password_999", "", "", "", "")
		if err != domain.ErrInvalidCredentials {
			t.Fatalf("expected ErrInvalidCredentials, got: %v", err)
		}
	})

	t.Run("disabled user is rejected with ErrAccountDisabled", func(t *testing.T) {
		pw, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
		_, _ = setup.userRepo.Create(ctx, &domain.User{
			Username:     "disabled_user",
			PasswordHash: pw,
			Role:         domain.RoleUser,
			IsApproved:   true,
			IsDisabled:   true,
		})
		_, err := setup.authService.Login(ctx, "disabled_user", "password123", "", "", "", "")
		if err != domain.ErrAccountDisabled {
			t.Fatalf("expected ErrAccountDisabled, got: %v", err)
		}
	})

	t.Run("unapproved user is rejected with ErrAccountPendingApproval", func(t *testing.T) {
		pw, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
		_, _ = setup.userRepo.Create(ctx, &domain.User{
			Username:     "pending_user",
			PasswordHash: pw,
			Role:         domain.RoleUser,
			IsApproved:   false,
			IsDisabled:   false,
		})
		_, err := setup.authService.Login(ctx, "pending_user", "password123", "", "", "", "")
		if err != domain.ErrAccountPendingApproval {
			t.Fatalf("expected ErrAccountPendingApproval, got: %v", err)
		}
	})
}

func TestAuthService_ValidateToken(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	tokens, err := setup.authService.Login(ctx, "admin", "password123", "device1", "Mac", "Client", "1.0")
	if err != nil {
		t.Fatalf("setup login failed: %v", err)
	}

	t.Run("valid access token returns live user with session ID", func(t *testing.T) {
		user, err := setup.authService.ValidateToken(ctx, tokens.AccessToken)
		if err != nil {
			t.Fatalf("unexpected validation error: %v", err)
		}
		if user.Username != "admin" || user.ID != 1 {
			t.Fatalf("expected admin ID 1, got %s ID %d", user.Username, user.ID)
		}
		if user.SessionID == "" {
			t.Fatal("expected non-empty SessionID")
		}
	})

	t.Run("refresh token rejected when presented for API validation", func(t *testing.T) {
		_, err := setup.authService.ValidateToken(ctx, tokens.RefreshToken)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
	})

	t.Run("token signed with different secret is rejected", func(t *testing.T) {
		otherService := services.NewAuthService(setup.userRepo, setup.sessionRepo, setup.appPassRepo, setup.inviteRepo, setup.activitySvc, "completely-different-secret-key")
		_, err := otherService.ValidateToken(ctx, tokens.AccessToken)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
	})

	t.Run("tampered or malformed token string is rejected", func(t *testing.T) {
		for _, tc := range []string{"", "not.a.token", tokens.AccessToken + "tampered"} {
			_, err := setup.authService.ValidateToken(ctx, tc)
			if err != domain.ErrUnauthorized {
				t.Fatalf("expected ErrUnauthorized for %q, got: %v", tc, err)
			}
		}
	})

	t.Run("expired token is rejected", func(t *testing.T) {
		expiredToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"token_type": "access",
			"username":   "admin",
			"uid":        "1",
			"sid":        "nonexistent",
			"exp":        time.Now().Add(-time.Hour).Unix(),
		})
		tokenStr, _ := expiredToken.SignedString([]byte(setup.secretKey))
		_, err := setup.authService.ValidateToken(ctx, tokenStr)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
	})

	t.Run("loads live user status and rejects disabled user", func(t *testing.T) {
		pw, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
		u, _ := setup.userRepo.Create(ctx, &domain.User{
			Username:     "livecheck",
			PasswordHash: pw,
			Role:         domain.RoleUser,
			IsApproved:   true,
			IsDisabled:   false,
			Permissions:  domain.DefaultUserPermissions(),
		})
		uTokens, err := setup.authService.Login(ctx, "livecheck", "password123", "d", "n", "c", "1")
		if err != nil {
			t.Fatalf("login failed: %v", err)
		}
		// Demote approval: ValidateToken must still allow non-disabled pending users through
		u.IsApproved = false
		_ = setup.userRepo.Update(ctx, u)
		validated, err := setup.authService.ValidateToken(ctx, uTokens.AccessToken)
		if err != nil {
			t.Fatalf("expected ValidateToken to allow non-disabled unapproved user, got: %v", err)
		}
		if validated.IsApproved {
			t.Fatal("expected live IsApproved=false from DB, not stale JWT")
		}

		// Now disable user: ValidateToken must reject with ErrAccountDisabled
		u.IsDisabled = true
		_ = setup.userRepo.Update(ctx, u)
		_, err = setup.authService.ValidateToken(ctx, uTokens.AccessToken)
		if err != domain.ErrAccountDisabled {
			t.Fatalf("expected ErrAccountDisabled, got: %v", err)
		}
	})
}

func TestAuthService_RefreshToken(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	tokens, err := setup.authService.Login(ctx, "admin", "password123", "device1", "Mac", "Client", "1.0")
	if err != nil {
		t.Fatalf("setup login failed: %v", err)
	}

	t.Run("valid refresh token rotates session and prevents replay", func(t *testing.T) {
		refreshed, err := setup.authService.RefreshToken(ctx, tokens.RefreshToken)
		if err != nil {
			t.Fatalf("unexpected refresh error: %v", err)
		}
		if refreshed == nil || refreshed.AccessToken == "" || refreshed.RefreshToken == "" {
			t.Fatal("expected new token pair")
		}

		_, err = setup.authService.RefreshToken(ctx, tokens.RefreshToken)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized on rotated token replay, got: %v", err)
		}

		newRefreshed, err := setup.authService.RefreshToken(ctx, refreshed.RefreshToken)
		if err != nil {
			t.Fatalf("expected new refresh token to be valid, got: %v", err)
		}
		if newRefreshed.AccessToken == "" {
			t.Fatal("expected valid access token")
		}
	})

	t.Run("access token rejected at refresh endpoint", func(t *testing.T) {
		_, err := setup.authService.RefreshToken(ctx, tokens.AccessToken)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
	})

	t.Run("disabled user rejected during refresh", func(t *testing.T) {
		pw, _ := bcrypt.GenerateFromPassword([]byte("password123"), 10)
		u, _ := setup.userRepo.Create(ctx, &domain.User{
			Username:     "disable_refresh",
			PasswordHash: pw,
			Role:         domain.RoleUser,
			IsApproved:   true,
			IsDisabled:   false,
		})
		ut, err := setup.authService.Login(ctx, "disable_refresh", "password123", "d", "n", "c", "1")
		if err != nil {
			t.Fatalf("login failed: %v", err)
		}
		u.IsDisabled = true
		_ = setup.userRepo.Update(ctx, u)

		_, err = setup.authService.RefreshToken(ctx, ut.RefreshToken)
		if err != domain.ErrAccountDisabled {
			t.Fatalf("expected ErrAccountDisabled, got: %v", err)
		}
	})

	t.Run("expired session is rejected and purged", func(t *testing.T) {
		expTokens, err := setup.authService.Login(ctx, "admin", "password123", "tv", "AppleTV", "App", "1.0")
		if err != nil {
			t.Fatalf("login failed: %v", err)
		}
		u, _ := setup.authService.ValidateToken(ctx, expTokens.AccessToken)
		setup.sessionRepo.mu.Lock()
		if sess, ok := setup.sessionRepo.sessions[u.SessionID]; ok {
			sess.RefreshExpiresAt = time.Now().UTC().Add(-24 * time.Hour)
		}
		setup.sessionRepo.mu.Unlock()

		_, err = setup.authService.RefreshToken(ctx, expTokens.RefreshToken)
		if err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
		if _, err := setup.sessionRepo.GetByID(ctx, u.SessionID); err != domain.ErrNotFound {
			t.Fatal("expected expired session to be purged")
		}
	})
}

func TestAuthService_Logout(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	tokens, err := setup.authService.Login(ctx, "admin", "password123", "device", "Mac", "Client", "1.0")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}
	user, err := setup.authService.ValidateToken(ctx, tokens.AccessToken)
	if err != nil {
		t.Fatalf("validation failed: %v", err)
	}

	if err := setup.authService.Logout(ctx, user.SessionID); err != nil {
		t.Fatalf("unexpected logout error: %v", err)
	}
	if _, err := setup.authService.ValidateToken(ctx, tokens.AccessToken); err != domain.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized post-logout, got: %v", err)
	}
	if err := setup.authService.Logout(ctx, ""); err != nil {
		t.Fatalf("expected nil for empty sessionID logout, got: %v", err)
	}
}

func TestAuthService_CreateUser_And_Wizard(t *testing.T) {
	ctx := context.Background()
	setup := newTestDAuthSetup()
	adminUser := &domain.User{ID: 1, Username: "admin", Role: domain.RoleAdmin}
	regularUser := &domain.User{ID: 2, Username: "regular", Role: domain.RoleUser}

	t.Run("validation errors", func(t *testing.T) {
		cases := []struct {
			username string
			password string
			want     error
		}{
			{"validuser", "1234567", domain.ErrPasswordTooShort},
			{"validuser", "1234567890123456789012345678901234567890123456789012345678901234567890123", domain.ErrPasswordTooLong},
			{"ab", "password123", domain.ErrInvalidUsername},
			{"john doe", "password123", domain.ErrInvalidUsername},
			{"admin", "password123", domain.ErrUserAlreadyExists},
		}
		for _, tc := range cases {
			_, err := setup.authService.CreateUser(ctx, adminUser, tc.username, tc.password, domain.RoleUser, false)
			if err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		}
	})

	t.Run("permissions", func(t *testing.T) {
		if _, err := setup.authService.CreateUser(ctx, nil, "new_member", "password123", 1, false); err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized, got: %v", err)
		}
		if _, err := setup.authService.CreateUser(ctx, regularUser, "new_member", "password123", 1, false); err != domain.ErrForbidden {
			t.Fatalf("expected ErrForbidden, got: %v", err)
		}
		created, err := setup.authService.CreateUser(ctx, adminUser, "new_member", "password123", domain.RoleUser, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if created.Role != domain.RoleUser || !created.IsApproved || created.IsDisabled {
			t.Fatalf("unexpected created user fields: %+v", created)
		}
	})

	t.Run("wizard mode creates first admin only when 0 users exist", func(t *testing.T) {
		emptyUsers := newMockDUserRepo()
		svc := services.NewAuthService(emptyUsers, newMockDSessionRepo(), newMockDAppPassRepo(), newMockDInviteRepo(), nil, "secret-123")
		u, err := svc.CreateUser(ctx, nil, "first_admin", "password123", domain.RoleUser, true)
		if err != nil {
			t.Fatalf("unexpected wizard create error: %v", err)
		}
		if u.Role != domain.RoleAdmin || !u.IsApproved {
			t.Fatalf("expected approved admin, got %+v", u)
		}
		if _, err := svc.CreateUser(ctx, nil, "attacker", "password123", domain.RoleAdmin, true); err != domain.ErrUserAlreadyExists {
			t.Fatalf("expected ErrUserAlreadyExists on second wizard call, got: %v", err)
		}
	})
}

func TestAuthService_RegisterWithInvite(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	perms := domain.UserPermissions{
		AllowDirectPlay:  true,
		AllowTranscoding: false,
		AllowDownload:    false,
		MaxBitrate:       5000000,
		AllLibraries:     false,
	}
	future := time.Now().UTC().Add(24 * time.Hour)
	past := time.Now().UTC().Add(-1 * time.Hour)

	invValid, _ := setup.inviteRepo.Create(ctx, &domain.Invite{
		Token:       "valid-tok",
		Email:       "alice@example.com",
		CreatedBy:   1,
		Role:        domain.RoleUser,
		Permissions: perms,
		LibraryIDs:  []int64{10, 20},
		MaxUses:     1,
		ExpiresAt:   &future,
	})
	_, _ = setup.inviteRepo.Create(ctx, &domain.Invite{
		Token:     "expired-tok",
		CreatedBy: 1,
		MaxUses:   5,
		ExpiresAt: &past,
	})

	t.Run("missing or unknown invite rejected", func(t *testing.T) {
		if _, _, err := setup.authService.RegisterWithInvite(ctx, "", "alice", "password123", "Alice", "alice@example.com"); err != domain.ErrInvalidInvite {
			t.Fatalf("expected ErrInvalidInvite, got %v", err)
		}
		if _, _, err := setup.authService.RegisterWithInvite(ctx, "nope", "alice", "password123", "Alice", "alice@example.com"); err != domain.ErrInvalidInvite {
			t.Fatalf("expected ErrInvalidInvite, got %v", err)
		}
	})

	t.Run("expired invite rejected", func(t *testing.T) {
		if _, _, err := setup.authService.RegisterWithInvite(ctx, "expired-tok", "alice", "password123", "Alice", ""); err != domain.ErrInviteExpired {
			t.Fatalf("expected ErrInviteExpired, got %v", err)
		}
	})

	t.Run("email mismatch rejected", func(t *testing.T) {
		if _, _, err := setup.authService.RegisterWithInvite(ctx, "valid-tok", "alice", "password123", "Alice", "bob@example.com"); err != domain.ErrInvalidInvite {
			t.Fatalf("expected ErrInvalidInvite on email mismatch, got %v", err)
		}
	})

	t.Run("valid invite creates user with role, permissions, libraries, tokens and increments use_count", func(t *testing.T) {
		u, tokens, err := setup.authService.RegisterWithInvite(ctx, "valid-tok", "alice", "password123", "Alice", "ALICE@example.com")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if u.IsApproved != true || u.Permissions.AllowTranscoding != false || u.Permissions.MaxBitrate != 5000000 {
			t.Fatalf("unexpected user permissions/approval: %+v", u)
		}
		if tokens == nil || tokens.AccessToken == "" {
			t.Fatal("expected tokens on invite registration")
		}
		libs, _ := setup.userRepo.GetLibraryAccess(ctx, u.ID)
		if len(libs) != 2 || libs[0] != 10 || libs[1] != 20 {
			t.Fatalf("expected library access [10 20], got %v", libs)
		}
		updatedInv, _ := setup.inviteRepo.GetByID(ctx, invValid.ID)
		if updatedInv.UseCount != 1 {
			t.Fatalf("expected use_count 1, got %d", updatedInv.UseCount)
		}

		// Second use of max_uses=1 invite must fail
		if _, _, err := setup.authService.RegisterWithInvite(ctx, "valid-tok", "alice2", "password123", "Alice2", "alice@example.com"); err != domain.ErrInviteExpired {
			t.Fatalf("expected ErrInviteExpired after max uses, got %v", err)
		}
	})
}

func TestAuthService_JellyfinAppPasswords(t *testing.T) {
	setup := newTestDAuthSetup()
	ctx := context.Background()

	t.Run("primary password MUST NEVER work for Jellyfin auth", func(t *testing.T) {
		_, _, _, err := setup.authService.AuthenticateJellyfin(ctx, "admin", "password123", "dev1", "Shield", "Jellyfin Android", "10.10", "127.0.0.1")
		if err != domain.ErrInvalidCredentials {
			t.Fatalf("expected ErrInvalidCredentials when using primary password for Jellyfin, got: %v", err)
		}
	})

	t.Run("create app password, authenticate by username or email, validate token, and revoke invalidates sessions", func(t *testing.T) {
		created, err := setup.authService.CreateAppPassword(ctx, 1, "Living Room TV", "")
		if err != nil {
			t.Fatalf("CreateAppPassword failed: %v", err)
		}
		if created.PlaintextPassword == "" || created.AppPassword.ID == 0 {
			t.Fatal("expected generated plaintext password and ID")
		}

		list, err := setup.authService.ListAppPasswords(ctx, 1)
		if err != nil || len(list) != 1 {
			t.Fatalf("expected 1 app password, got len=%d err=%v", len(list), err)
		}

		// Authenticate using email
		user, sess, opaqueTok, err := setup.authService.AuthenticateJellyfin(ctx, "admin@example.com", created.PlaintextPassword, "tv-1", "LG TV", "Jellyfin Web", "10.10", "10.0.0.2")
		if err != nil {
			t.Fatalf("AuthenticateJellyfin failed: %v", err)
		}
		if opaqueTok == "" || sess.SessionType != domain.SessionTypeJellyfin || sess.AppPasswordID == nil {
			t.Fatalf("unexpected Jellyfin session: %+v", sess)
		}
		if user.SessionID != sess.ID || user.AppPasswordID == nil {
			t.Fatalf("expected user SessionID and AppPasswordID populated")
		}

		// Validate Jellyfin token
		valUser, valSess, err := setup.authService.ValidateJellyfinToken(ctx, opaqueTok)
		if err != nil {
			t.Fatalf("ValidateJellyfinToken failed: %v", err)
		}
		if valUser.ID != 1 || valSess.ID != sess.ID {
			t.Fatalf("unexpected validated user/session")
		}

		// Wrong user cannot revoke another user's app password
		if err := setup.authService.RevokeAppPassword(ctx, 999, created.AppPassword.ID); err != domain.ErrForbidden {
			t.Fatalf("expected ErrForbidden for non-owner revoke, got %v", err)
		}

		// Owner revokes app password -> immediately invalidates session and rejects token
		if err := setup.authService.RevokeAppPassword(ctx, 1, created.AppPassword.ID); err != nil {
			t.Fatalf("RevokeAppPassword failed: %v", err)
		}

		if _, _, err := setup.authService.ValidateJellyfinToken(ctx, opaqueTok); err != domain.ErrUnauthorized {
			t.Fatalf("expected ErrUnauthorized after session deleted on revoke, got %v", err)
		}

		// Revoked app password cannot authenticate anymore
		if _, _, _, err := setup.authService.AuthenticateJellyfin(ctx, "admin", created.PlaintextPassword, "tv-2", "LG", "JF", "10.10", ""); err != domain.ErrInvalidCredentials {
			t.Fatalf("expected ErrInvalidCredentials for revoked app password, got %v", err)
		}
	})

	t.Run("custom app password length bounds", func(t *testing.T) {
		if _, err := setup.authService.CreateAppPassword(ctx, 1, "short", "123"); err != domain.ErrPasswordTooShort {
			t.Fatalf("expected ErrPasswordTooShort, got %v", err)
		}
		if _, err := setup.authService.CreateAppPassword(ctx, 1, "", "validpass123"); err != domain.ErrInvalidInput {
			t.Fatalf("expected ErrInvalidInput for empty name, got %v", err)
		}
	})

	t.Run("ChangePassword updates password hash", func(t *testing.T) {
		if err := setup.authService.ChangePassword(ctx, 1, "wrongpass", "newpassword123"); err != domain.ErrInvalidCredentials {
			t.Fatalf("expected ErrInvalidCredentials, got %v", err)
		}
		if err := setup.authService.ChangePassword(ctx, 1, "password123", "newpassword123"); err != nil {
			t.Fatalf("ChangePassword failed: %v", err)
		}
		if _, err := setup.authService.Login(ctx, "admin", "newpassword123", "", "", "", ""); err != nil {
			t.Fatalf("login with new password failed: %v", err)
		}
	})
}
