package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

const (
	accessTokenTTL  = 20 * time.Minute
	refreshTokenTTL = 300 * time.Hour
	jellyfinTTL     = 10 * 365 * 24 * time.Hour
)

type AuthService interface {
	Login(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error)
	RefreshToken(ctx context.Context, refreshTokenString string) (*domain.TokenPair, error)
	CreateUser(ctx context.Context, currentUser *domain.User, username, password string, permLevel int64, isWizardMode bool) (*domain.User, error)
	RegisterWithInvite(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error)
	ValidateToken(ctx context.Context, tokenString string) (*domain.User, error)
	Logout(ctx context.Context, sessionID string) error
	ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error
	IssueTokensForUser(ctx context.Context, user *domain.User, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error)

	// Strict Jellyfin App Passwords & Session Auth
	CreateAppPassword(ctx context.Context, userID int64, name, customPassword string) (*domain.JellyfinAppPasswordCreated, error)
	ListAppPasswords(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error)
	RevokeAppPassword(ctx context.Context, userID int64, appPasswordID int64) error
	AuthenticateJellyfin(ctx context.Context, usernameOrEmail, password, deviceID, deviceName, clientName, clientVersion, remoteAddr string) (*domain.User, *domain.Session, string, error)
	ValidateJellyfinToken(ctx context.Context, token string) (*domain.User, *domain.Session, error)
}

type authService struct {
	userRepo    repository.UserRepository
	sessionRepo repository.SessionRepository
	appPassRepo repository.AppPasswordRepository
	inviteRepo  repository.InviteRepository
	activitySvc ActivityService
	secretKey   string
}

func NewAuthService(
	userRepo repository.UserRepository,
	sessionRepo repository.SessionRepository,
	appPassRepo repository.AppPasswordRepository,
	inviteRepo repository.InviteRepository,
	activitySvc ActivityService,
	secretKey string,
) AuthService {
	return &authService{
		userRepo:    userRepo,
		sessionRepo: sessionRepo,
		appPassRepo: appPassRepo,
		inviteRepo:  inviteRepo,
		activitySvc: activitySvc,
		secretKey:   secretKey,
	}
}

func validateUsername(username string) (string, error) {
	u := strings.TrimSpace(username)
	if len(u) < 3 || len(u) > 64 || !usernameRegex.MatchString(u) {
		return "", domain.ErrInvalidUsername
	}
	return u, nil
}

func validatePassword(password string) error {
	if len(password) < 8 {
		return domain.ErrPasswordTooShort
	}
	if len(password) > 72 {
		return domain.ErrPasswordTooLong
	}
	return nil
}

func (s *authService) Login(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	ident := strings.TrimSpace(username)
	if ident == "" || password == "" {
		return nil, domain.ErrInvalidCredentials
	}

	user, err := s.userRepo.GetByUsername(ctx, ident)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) && strings.Contains(ident, "@") {
			user, err = s.userRepo.GetByEmail(ctx, ident)
		}
		if err != nil || user == nil {
			return nil, domain.ErrInvalidCredentials
		}
	}

	if len(user.PasswordHash) == 0 {
		return nil, domain.ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword(user.PasswordHash, []byte(password)); err != nil {
		return nil, domain.ErrInvalidCredentials
	}

	if user.IsDisabled {
		return nil, domain.ErrAccountDisabled
	}
	if !user.IsApproved {
		return nil, domain.ErrAccountPendingApproval
	}

	tokens, err := s.IssueTokensForUser(ctx, user, device, deviceName, clientName, clientVersion)
	if err != nil {
		return nil, err
	}

	s.logActivity(ctx, &user.ID, "auth.login", fmt.Sprintf("User %s logged in", user.Username), "info", "")
	return tokens, nil
}

func (s *authService) IssueTokensForUser(ctx context.Context, user *domain.User, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	if user.IsDisabled {
		return nil, domain.ErrAccountDisabled
	}
	if !user.IsApproved {
		return nil, domain.ErrAccountPendingApproval
	}

	now := time.Now().UTC()
	sessionID := domain.NewUUID()
	tokens, err := s.generateTokens(user, sessionID, now)
	if err != nil {
		return nil, err
	}

	session := &domain.Session{
		ID:               sessionID,
		UserID:           user.ID,
		SessionType:      domain.SessionTypePequod,
		AccessToken:      tokens.AccessToken,
		RefreshToken:     tokens.RefreshToken,
		DeviceID:         device,
		DeviceName:       deviceName,
		ClientName:       clientName,
		ClientVersion:    clientVersion,
		CreatedAt:        now,
		LastActivityAt:   now,
		AccessExpiresAt:  now.Add(accessTokenTTL),
		RefreshExpiresAt: now.Add(refreshTokenTTL),
	}

	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to persist user session: %w", err)
	}

	_ = s.userRepo.UpdateLastLogin(ctx, user.ID, now)
	return tokens, nil
}

func (s *authService) RefreshToken(ctx context.Context, refreshTokenString string) (*domain.TokenPair, error) {
	token, err := jwt.Parse(refreshTokenString, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(s.secretKey), nil
	})
	if err != nil || !token.Valid {
		return nil, domain.ErrUnauthorized
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, domain.ErrUnauthorized
	}

	tokenType, ok := claims["token_type"].(string)
	if !ok || tokenType != "refresh" {
		return nil, domain.ErrUnauthorized
	}

	sid, _ := claims["sid"].(string)
	if sid == "" {
		return nil, domain.ErrUnauthorized
	}

	activeSession, err := s.sessionRepo.GetByID(ctx, sid)
	if err != nil || activeSession == nil {
		return nil, domain.ErrUnauthorized
	}
	if activeSession.SessionType != "" && activeSession.SessionType != domain.SessionTypePequod {
		return nil, domain.ErrUnauthorized
	}

	now := time.Now().UTC()
	if now.After(activeSession.RefreshExpiresAt) {
		_ = s.sessionRepo.Delete(ctx, sid)
		return nil, domain.ErrUnauthorized
	}

	var uid int64
	if uidStr, ok := claims["uid"].(string); ok && uidStr != "" {
		uid, _ = strconv.ParseInt(uidStr, 10, 64)
	}
	if uid <= 0 {
		uid = activeSession.UserID
	}

	user, err := s.userRepo.GetByID(ctx, uid)
	if err != nil || user == nil {
		return nil, domain.ErrUnauthorized
	}
	if user.IsDisabled {
		return nil, domain.ErrAccountDisabled
	}

	newSessionID := domain.NewUUID()
	tokens, err := s.generateTokens(user, newSessionID, now)
	if err != nil {
		return nil, err
	}

	newSession := &domain.Session{
		ID:               newSessionID,
		UserID:           user.ID,
		SessionType:      domain.SessionTypePequod,
		AccessToken:      tokens.AccessToken,
		RefreshToken:     tokens.RefreshToken,
		DeviceID:         activeSession.DeviceID,
		DeviceName:       activeSession.DeviceName,
		ClientName:       activeSession.ClientName,
		ClientVersion:    activeSession.ClientVersion,
		RemoteAddr:       activeSession.RemoteAddr,
		CreatedAt:        now,
		LastActivityAt:   now,
		AccessExpiresAt:  now.Add(accessTokenTTL),
		RefreshExpiresAt: now.Add(refreshTokenTTL),
	}

	if err := s.sessionRepo.Create(ctx, newSession); err != nil {
		return nil, fmt.Errorf("failed to persist refreshed session: %w", err)
	}

	_ = s.sessionRepo.Delete(ctx, sid)
	return tokens, nil
}

func (s *authService) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.sessionRepo.Delete(ctx, sessionID)
}

func (s *authService) CreateUser(ctx context.Context, currentUser *domain.User, username, password string, permLevel int64, isWizardMode bool) (*domain.User, error) {
	cleanUsername, err := validateUsername(username)
	if err != nil {
		return nil, err
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}

	existing, err := s.userRepo.GetByUsername(ctx, cleanUsername)
	if err == nil && existing != nil {
		return nil, domain.ErrUserAlreadyExists
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return nil, err
	}

	role := int(permLevel)
	if isWizardMode {
		count, err := s.userRepo.Count(ctx)
		if err != nil {
			return nil, err
		}
		if count > 0 {
			return nil, domain.ErrUserAlreadyExists
		}
		role = domain.RoleAdmin
	} else {
		if currentUser == nil {
			return nil, domain.ErrUnauthorized
		}
		if currentUser.Role != domain.RoleAdmin {
			return nil, domain.ErrForbidden
		}
		if role != domain.RoleAdmin && role != domain.RoleUser {
			role = domain.RoleUser
		}
	}

	now := time.Now().UTC()
	created, err := s.userRepo.Create(ctx, &domain.User{
		UUID:         domain.NewUUID(),
		Username:     cleanUsername,
		PasswordHash: hashedPassword,
		Role:         role,
		IsApproved:   true,
		IsDisabled:   false,
		Permissions:  domain.DefaultUserPermissions(),
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return nil, err
	}

	s.logActivity(ctx, &created.ID, "user.created", fmt.Sprintf("User %s created", created.Username), "info", "")
	return created, nil
}

func (s *authService) RegisterWithInvite(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error) {
	token = strings.TrimSpace(token)
	if token == "" || s.inviteRepo == nil {
		return nil, nil, domain.ErrInvalidInvite
	}

	cleanUsername, err := validateUsername(username)
	if err != nil {
		return nil, nil, err
	}
	if err := validatePassword(password); err != nil {
		return nil, nil, err
	}

	existing, err := s.userRepo.GetByUsername(ctx, cleanUsername)
	if err == nil && existing != nil {
		return nil, nil, domain.ErrUserAlreadyExists
	}

	invite, err := s.inviteRepo.GetByToken(ctx, token)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, domain.ErrInvalidInvite
		}
		return nil, nil, err
	}

	now := time.Now().UTC()
	if invite.ExpiresAt != nil && now.After(*invite.ExpiresAt) {
		return nil, nil, domain.ErrInviteExpired
	}
	if invite.MaxUses > 0 && invite.UseCount >= invite.MaxUses {
		return nil, nil, domain.ErrInviteExpired
	}

	cleanEmail := strings.TrimSpace(email)
	if invite.Email != "" && !strings.EqualFold(cleanEmail, strings.TrimSpace(invite.Email)) {
		return nil, nil, domain.ErrInvalidInvite
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return nil, nil, err
	}

	if err := s.inviteRepo.IncrementUseCount(ctx, invite.ID); err != nil {
		return nil, nil, err
	}

	createdUser, err := s.userRepo.Create(ctx, &domain.User{
		UUID:         domain.NewUUID(),
		Username:     cleanUsername,
		Email:        cleanEmail,
		DisplayName:  strings.TrimSpace(displayName),
		PasswordHash: hashedPassword,
		Role:         invite.Role,
		IsApproved:   true,
		IsDisabled:   false,
		Permissions:  invite.Permissions,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return nil, nil, err
	}

	if len(invite.LibraryIDs) > 0 {
		if err := s.userRepo.SetLibraryAccess(ctx, createdUser.ID, invite.LibraryIDs); err != nil {
			return nil, nil, err
		}
	}

	tokens, err := s.IssueTokensForUser(ctx, createdUser, "web", "Browser", "Pequod Web", "1.0")
	if err != nil {
		return nil, nil, err
	}

	s.logActivity(ctx, &createdUser.ID, "user.registered", fmt.Sprintf("User %s registered via invite", createdUser.Username), "info", "")
	return createdUser, tokens, nil
}

func (s *authService) ValidateToken(ctx context.Context, tokenString string) (*domain.User, error) {
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(s.secretKey), nil
	})
	if err != nil || !token.Valid {
		return nil, domain.ErrUnauthorized
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, domain.ErrUnauthorized
	}

	tokenType, ok := claims["token_type"].(string)
	if !ok || tokenType != "access" {
		return nil, domain.ErrUnauthorized
	}

	sid, _ := claims["sid"].(string)
	uidStr, _ := claims["uid"].(string)
	if sid == "" || uidStr == "" {
		return nil, domain.ErrUnauthorized
	}

	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || uid <= 0 {
		return nil, domain.ErrUnauthorized
	}

	activeSession, err := s.sessionRepo.GetByID(ctx, sid)
	if err != nil || activeSession == nil {
		return nil, domain.ErrUnauthorized
	}
	if activeSession.SessionType != "" && activeSession.SessionType != domain.SessionTypePequod {
		return nil, domain.ErrUnauthorized
	}
	if time.Now().UTC().After(activeSession.AccessExpiresAt) {
		return nil, domain.ErrUnauthorized
	}
	if activeSession.UserID != uid {
		return nil, domain.ErrUnauthorized
	}

	user, err := s.userRepo.GetByID(ctx, uid)
	if err != nil || user == nil {
		return nil, domain.ErrUnauthorized
	}
	if user.IsDisabled {
		return nil, domain.ErrAccountDisabled
	}

	user.SessionID = sid
	return user, nil
}

func (s *authService) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	if len(user.PasswordHash) > 0 {
		if err := bcrypt.CompareHashAndPassword(user.PasswordHash, []byte(currentPassword)); err != nil {
			return domain.ErrInvalidCredentials
		}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(newPassword), 12)
	if err != nil {
		return err
	}

	if err := s.userRepo.UpdatePassword(ctx, userID, hashed); err != nil {
		return err
	}

	s.logActivity(ctx, &userID, "user.password_changed", fmt.Sprintf("User %s changed password", user.Username), "info", "")
	return nil
}

func (s *authService) CreateAppPassword(ctx context.Context, userID int64, name, customPassword string) (*domain.JellyfinAppPasswordCreated, error) {
	if s.appPassRepo == nil {
		return nil, domain.ErrInvalidInput
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, domain.ErrInvalidInput
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	plaintext := customPassword
	if plaintext != "" {
		if err := validatePassword(plaintext); err != nil {
			return nil, err
		}
	} else {
		plaintext, err = randomHex(16)
		if err != nil {
			return nil, err
		}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(plaintext), 12)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	created, err := s.appPassRepo.Create(ctx, &domain.JellyfinAppPassword{
		UUID:         domain.NewUUID(),
		UserID:       userID,
		Name:         cleanName,
		PasswordHash: hash,
		CreatedAt:    now,
	})
	if err != nil {
		return nil, err
	}

	s.logActivity(ctx, &user.ID, "jellyfin.app_password_created", fmt.Sprintf("Created Jellyfin app password %q", cleanName), "info", "")
	return &domain.JellyfinAppPasswordCreated{
		AppPassword:       *created,
		PlaintextPassword: plaintext,
	}, nil
}

func (s *authService) ListAppPasswords(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	if s.appPassRepo == nil {
		return []domain.JellyfinAppPassword{}, nil
	}
	return s.appPassRepo.GetByUserID(ctx, userID)
}

func (s *authService) RevokeAppPassword(ctx context.Context, userID int64, appPasswordID int64) error {
	if s.appPassRepo == nil {
		return domain.ErrNotFound
	}
	ap, err := s.appPassRepo.GetByID(ctx, appPasswordID)
	if err != nil {
		return err
	}
	if ap.UserID != userID {
		return domain.ErrForbidden
	}

	if ap.RevokedAt == nil {
		if err := s.appPassRepo.Revoke(ctx, appPasswordID, time.Now().UTC()); err != nil {
			return err
		}
	}
	if err := s.sessionRepo.DeleteByAppPasswordID(ctx, appPasswordID); err != nil {
		return err
	}

	s.logActivity(ctx, &userID, "jellyfin.app_password_revoked", fmt.Sprintf("Revoked Jellyfin app password %q", ap.Name), "info", "")
	return nil
}

func (s *authService) AuthenticateJellyfin(ctx context.Context, usernameOrEmail, password, deviceID, deviceName, clientName, clientVersion, remoteAddr string) (*domain.User, *domain.Session, string, error) {
	ident := strings.TrimSpace(usernameOrEmail)
	if ident == "" || password == "" || s.appPassRepo == nil {
		return nil, nil, "", domain.ErrInvalidCredentials
	}

	user, err := s.userRepo.GetByUsername(ctx, ident)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) && strings.Contains(ident, "@") {
			user, err = s.userRepo.GetByEmail(ctx, ident)
		}
		if err != nil || user == nil {
			return nil, nil, "", domain.ErrInvalidCredentials
		}
	}

	activePasswords, err := s.appPassRepo.GetActiveByUserID(ctx, user.ID)
	if err != nil {
		return nil, nil, "", err
	}

	var matchedAP *domain.JellyfinAppPassword
	for i := range activePasswords {
		ap := &activePasswords[i]
		if ap.RevokedAt != nil {
			continue
		}
		if bcrypt.CompareHashAndPassword(ap.PasswordHash, []byte(password)) == nil {
			matchedAP = ap
			break
		}
	}
	if matchedAP == nil {
		return nil, nil, "", domain.ErrInvalidCredentials
	}

	if user.IsDisabled {
		return nil, nil, "", domain.ErrAccountDisabled
	}
	if !user.IsApproved {
		return nil, nil, "", domain.ErrAccountPendingApproval
	}

	opaqueToken, err := randomHex(32)
	if err != nil {
		return nil, nil, "", err
	}
	tokenHash := sha256Hex(opaqueToken)

	now := time.Now().UTC()
	expiresAt := now.Add(jellyfinTTL)
	apID := matchedAP.ID

	session := &domain.Session{
		ID:               domain.NewUUID(),
		UserID:           user.ID,
		SessionType:      domain.SessionTypeJellyfin,
		AppPasswordID:    &apID,
		TokenHash:        tokenHash,
		DeviceID:         deviceID,
		DeviceName:       deviceName,
		ClientName:       clientName,
		ClientVersion:    clientVersion,
		RemoteAddr:       remoteAddr,
		CreatedAt:        now,
		LastActivityAt:   now,
		AccessExpiresAt:  expiresAt,
		RefreshExpiresAt: expiresAt,
	}

	if err := s.sessionRepo.Create(ctx, session); err != nil {
		return nil, nil, "", err
	}

	_ = s.appPassRepo.UpdateLastUsed(ctx, apID, now)
	_ = s.userRepo.UpdateLastLogin(ctx, user.ID, now)

	user.SessionID = session.ID
	user.AppPasswordID = &apID

	s.logActivity(ctx, &user.ID, "jellyfin.login", fmt.Sprintf("Jellyfin client %s (%s) authenticated as %s", clientName, deviceName, user.Username), "info", "")
	return user, session, opaqueToken, nil
}

func (s *authService) ValidateJellyfinToken(ctx context.Context, token string) (*domain.User, *domain.Session, error) {
	token = strings.TrimSpace(token)
	if token == "" || s.appPassRepo == nil {
		return nil, nil, domain.ErrUnauthorized
	}

	tokenHash := sha256Hex(token)
	session, err := s.sessionRepo.GetByTokenHash(ctx, tokenHash)
	if err != nil || session == nil {
		return nil, nil, domain.ErrUnauthorized
	}
	if session.SessionType != domain.SessionTypeJellyfin || session.AppPasswordID == nil {
		return nil, nil, domain.ErrUnauthorized
	}

	now := time.Now().UTC()
	if now.After(session.RefreshExpiresAt) {
		return nil, nil, domain.ErrUnauthorized
	}

	ap, err := s.appPassRepo.GetByID(ctx, *session.AppPasswordID)
	if err != nil || ap == nil {
		return nil, nil, domain.ErrUnauthorized
	}
	if ap.RevokedAt != nil {
		return nil, nil, domain.ErrAppPasswordRevoked
	}

	user, err := s.userRepo.GetByID(ctx, session.UserID)
	if err != nil || user == nil {
		return nil, nil, domain.ErrUnauthorized
	}
	if user.IsDisabled {
		return nil, nil, domain.ErrAccountDisabled
	}
	if !user.IsApproved {
		return nil, nil, domain.ErrAccountPendingApproval
	}

	_ = s.sessionRepo.TouchActivity(ctx, session.ID, now)
	session.LastActivityAt = now
	user.SessionID = session.ID
	user.AppPasswordID = session.AppPasswordID

	return user, session, nil
}

func (s *authService) generateTokens(user *domain.User, sessionID string, now time.Time) (*domain.TokenPair, error) {
	accessToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"token_type": "access",
		"username":   user.Username,
		"uid":        fmt.Sprint(user.ID),
		"uuid":       user.UUID,
		"role":       user.Role,
		"sid":        sessionID,
		"iat":        now.Unix(),
		"exp":        now.Add(accessTokenTTL).Unix(),
	})
	refreshToken := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"token_type": "refresh",
		"username":   user.Username,
		"uid":        fmt.Sprint(user.ID),
		"uuid":       user.UUID,
		"sid":        sessionID,
		"iat":        now.Unix(),
		"exp":        now.Add(refreshTokenTTL).Unix(),
	})

	accessStr, err := accessToken.SignedString([]byte(s.secretKey))
	if err != nil {
		return nil, err
	}
	refreshStr, err := refreshToken.SignedString([]byte(s.secretKey))
	if err != nil {
		return nil, err
	}

	return &domain.TokenPair{
		AccessToken:  accessStr,
		RefreshToken: refreshStr,
	}, nil
}

func (s *authService) logActivity(ctx context.Context, userID *int64, eventType, message, severity, metadata string) {
	if s.activitySvc != nil {
		s.activitySvc.Log(ctx, userID, eventType, nil, message, severity, metadata)
	}
}

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func sha256Hex(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}
