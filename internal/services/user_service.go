package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type CreateUserParams struct {
	Username    string
	Password    string
	Email       string
	DisplayName string
	Role        int
	Permissions *domain.UserPermissions
	LibraryIDs  []int64
}

type UpdateUserParams struct {
	Email       *string
	DisplayName *string
	AvatarURL   *string
	Role        *int
	IsApproved  *bool
	IsDisabled  *bool
	Permissions *domain.UserPermissions
}

type CreateInviteParams struct {
	Email          string
	Role           int
	Permissions    *domain.UserPermissions
	LibraryIDs     []int64
	MaxUses        int
	ExpiresInHours int
}

type UserService interface {
	GetByID(ctx context.Context, id int64) (*domain.User, error)
	GetByUUID(ctx context.Context, uuid string) (*domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
	CreateUser(ctx context.Context, params CreateUserParams) (*domain.User, error)
	UpdateUser(ctx context.Context, id int64, params UpdateUserParams) (*domain.User, error)
	DeleteUser(ctx context.Context, id int64) error
	ApproveUser(ctx context.Context, id int64) (*domain.User, error)
	SetLibraryAccess(ctx context.Context, userID int64, allLibraries bool, libraryIDs []int64) error
	GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error)
	CreateInvite(ctx context.Context, createdBy int64, params CreateInviteParams) (*domain.Invite, error)
	ListInvites(ctx context.Context) ([]domain.Invite, error)
	GetInviteByToken(ctx context.Context, token string) (*domain.Invite, error)
	RevokeInvite(ctx context.Context, id int64) error
	ListUserSessions(ctx context.Context, userID int64) ([]domain.Session, error)
	RevokeSession(ctx context.Context, userID int64, sessionID string, isAdmin bool) error
	ListActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error)
}

type userService struct {
	userRepo    repository.UserRepository
	inviteRepo  repository.InviteRepository
	sessionRepo repository.SessionRepository
	activitySvc ActivityService
}

func NewUserService(
	userRepo repository.UserRepository,
	inviteRepo repository.InviteRepository,
	sessionRepo repository.SessionRepository,
	activitySvc ActivityService,
) UserService {
	return &userService{
		userRepo:    userRepo,
		inviteRepo:  inviteRepo,
		sessionRepo: sessionRepo,
		activitySvc: activitySvc,
	}
}

func (s *userService) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	return s.userRepo.GetByID(ctx, id)
}

func (s *userService) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	return s.userRepo.GetByUUID(ctx, domain.NormalizeUUID(uuid))
}

func (s *userService) ListUsers(ctx context.Context) ([]domain.User, error) {
	return s.userRepo.GetAll(ctx)
}

func (s *userService) CreateUser(ctx context.Context, params CreateUserParams) (*domain.User, error) {
	cleanUsername, err := validateUsername(params.Username)
	if err != nil {
		return nil, err
	}
	if err := validatePassword(params.Password); err != nil {
		return nil, err
	}

	existing, err := s.userRepo.GetByUsername(ctx, cleanUsername)
	if err == nil && existing != nil {
		return nil, domain.ErrUserAlreadyExists
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(params.Password), 12)
	if err != nil {
		return nil, err
	}

	perms := domain.DefaultUserPermissions()
	if params.Permissions != nil {
		perms = *params.Permissions
	}
	role := params.Role
	if role != domain.RoleAdmin && role != domain.RoleUser {
		role = domain.RoleUser
	}

	now := time.Now().UTC()
	created, err := s.userRepo.Create(ctx, &domain.User{
		UUID:         domain.NewUUID(),
		Username:     cleanUsername,
		Email:        strings.TrimSpace(params.Email),
		DisplayName:  strings.TrimSpace(params.DisplayName),
		PasswordHash: hashed,
		Role:         role,
		IsApproved:   true,
		IsDisabled:   false,
		Permissions:  perms,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return nil, err
	}

	if len(params.LibraryIDs) > 0 || !perms.AllLibraries {
		if err := s.userRepo.SetLibraryAccess(ctx, created.ID, params.LibraryIDs); err != nil {
			return nil, err
		}
	}

	s.logActivity(ctx, &created.ID, "admin.user_created", fmt.Sprintf("Admin created user %s", created.Username), "info", "")
	return created, nil
}

func (s *userService) UpdateUser(ctx context.Context, id int64, params UpdateUserParams) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if params.Email != nil {
		user.Email = strings.TrimSpace(*params.Email)
	}
	if params.DisplayName != nil {
		user.DisplayName = strings.TrimSpace(*params.DisplayName)
	}
	if params.AvatarURL != nil {
		user.AvatarURL = strings.TrimSpace(*params.AvatarURL)
	}
	if params.Role != nil {
		if *params.Role != domain.RoleAdmin && *params.Role != domain.RoleUser {
			return nil, domain.ErrInvalidInput
		}
		user.Role = *params.Role
	}
	if params.IsApproved != nil {
		user.IsApproved = *params.IsApproved
	}
	if params.IsDisabled != nil {
		user.IsDisabled = *params.IsDisabled
	}
	if params.Permissions != nil {
		user.Permissions = *params.Permissions
	}
	user.UpdatedAt = time.Now().UTC()

	if err := s.userRepo.Update(ctx, user); err != nil {
		return nil, err
	}

	if params.IsDisabled != nil && *params.IsDisabled && s.sessionRepo != nil {
		if err := s.sessionRepo.DeleteByUserID(ctx, id); err != nil {
			return nil, err
		}
		s.logActivity(ctx, &id, "admin.user_disabled", fmt.Sprintf("User %s disabled and all sessions revoked", user.Username), "warn", "")
	}

	return user, nil
}

func (s *userService) DeleteUser(ctx context.Context, id int64) error {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if s.sessionRepo != nil {
		_ = s.sessionRepo.DeleteByUserID(ctx, id)
	}
	if err := s.userRepo.Delete(ctx, id); err != nil {
		return err
	}

	s.logActivity(ctx, nil, "admin.user_deleted", fmt.Sprintf("Deleted user %s (id=%d)", user.Username, id), "warn", "")
	return nil
}

func (s *userService) ApproveUser(ctx context.Context, id int64) (*domain.User, error) {
	user, err := s.userRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	user.IsApproved = true
	user.UpdatedAt = time.Now().UTC()
	if err := s.userRepo.Update(ctx, user); err != nil {
		return nil, err
	}

	s.logActivity(ctx, &id, "admin.user_approved", fmt.Sprintf("Approved user %s", user.Username), "info", "")
	return user, nil
}

func (s *userService) SetLibraryAccess(ctx context.Context, userID int64, allLibraries bool, libraryIDs []int64) error {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	user.Permissions.AllLibraries = allLibraries
	user.UpdatedAt = time.Now().UTC()
	if err := s.userRepo.Update(ctx, user); err != nil {
		return err
	}
	return s.userRepo.SetLibraryAccess(ctx, userID, libraryIDs)
}

func (s *userService) GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error) {
	if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
		return nil, err
	}
	return s.userRepo.GetLibraryAccess(ctx, userID)
}

func (s *userService) CreateInvite(ctx context.Context, createdBy int64, params CreateInviteParams) (*domain.Invite, error) {
	perms := domain.DefaultUserPermissions()
	if params.Permissions != nil {
		perms = *params.Permissions
	}
	role := params.Role
	if role != domain.RoleAdmin && role != domain.RoleUser {
		role = domain.RoleUser
	}
	maxUses := params.MaxUses
	if maxUses <= 0 {
		maxUses = 1
	}

	now := time.Now().UTC()
	var expiresAt *time.Time
	if params.ExpiresInHours > 0 {
		t := now.Add(time.Duration(params.ExpiresInHours) * time.Hour)
		expiresAt = &t
	}

	token, err := randomHex(16)
	if err != nil {
		return nil, err
	}

	libIDs := params.LibraryIDs
	if libIDs == nil {
		libIDs = []int64{}
	}

	created, err := s.inviteRepo.Create(ctx, &domain.Invite{
		Token:       token,
		Email:       strings.TrimSpace(params.Email),
		CreatedBy:   createdBy,
		Role:        role,
		Permissions: perms,
		LibraryIDs:  libIDs,
		MaxUses:     maxUses,
		UseCount:    0,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
	})
	if err != nil {
		return nil, err
	}

	s.logActivity(ctx, &createdBy, "admin.invite_created", fmt.Sprintf("Created invite (max_uses=%d)", maxUses), "info", "")
	return created, nil
}

func (s *userService) ListInvites(ctx context.Context) ([]domain.Invite, error) {
	return s.inviteRepo.GetAll(ctx)
}

func (s *userService) GetInviteByToken(ctx context.Context, token string) (*domain.Invite, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, domain.ErrInvalidInvite
	}
	invite, err := s.inviteRepo.GetByToken(ctx, token)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrInvalidInvite
		}
		return nil, err
	}
	if invite.ExpiresAt != nil && time.Now().UTC().After(*invite.ExpiresAt) {
		return nil, domain.ErrInviteExpired
	}
	if invite.MaxUses > 0 && invite.UseCount >= invite.MaxUses {
		return nil, domain.ErrInviteExpired
	}
	return invite, nil
}

func (s *userService) RevokeInvite(ctx context.Context, id int64) error {
	if _, err := s.inviteRepo.GetByID(ctx, id); err != nil {
		return err
	}
	if err := s.inviteRepo.Delete(ctx, id); err != nil {
		return err
	}
	s.logActivity(ctx, nil, "admin.invite_revoked", fmt.Sprintf("Revoked invite id=%d", id), "info", "")
	return nil
}

func (s *userService) ListUserSessions(ctx context.Context, userID int64) ([]domain.Session, error) {
	return s.sessionRepo.GetByUserID(ctx, userID)
}

func (s *userService) RevokeSession(ctx context.Context, userID int64, sessionID string, isAdmin bool) error {
	sess, err := s.sessionRepo.GetByID(ctx, sessionID)
	if err != nil {
		return err
	}
	if !isAdmin && sess.UserID != userID {
		return domain.ErrForbidden
	}
	return s.sessionRepo.Delete(ctx, sessionID)
}

func (s *userService) ListActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error) {
	return s.sessionRepo.GetActiveJellyfinSessions(ctx)
}

func (s *userService) logActivity(ctx context.Context, userID *int64, eventType, message, severity, metadata string) {
	if s.activitySvc != nil {
		s.activitySvc.Log(ctx, userID, eventType, nil, message, severity, metadata)
	}
}
