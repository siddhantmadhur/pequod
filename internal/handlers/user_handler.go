package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type UserHandler struct {
	userService     services.UserService
	authService     services.AuthService
	oauthService    services.OAuthService
	activityService services.ActivityService
	mediaService    services.MediaService
}

func NewUserHandler(
	userService services.UserService,
	authService services.AuthService,
	oauthService services.OAuthService,
	activityService services.ActivityService,
	mediaService services.MediaService,
) *UserHandler {
	return &UserHandler{
		userService:     userService,
		authService:     authService,
		oauthService:    oauthService,
		activityService: activityService,
		mediaService:    mediaService,
	}
}

type InviteSummaryResponse struct {
	Token     string     `json:"token"`
	Email     string     `json:"email,omitempty"`
	Role      int        `json:"role"`
	MaxUses   int        `json:"max_uses"`
	UseCount  int        `json:"use_count"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (h *UserHandler) GetInviteSummary(c echo.Context) error {
	invite, err := h.userService.GetInviteByToken(c.Request().Context(), c.Param("token"))
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, InviteSummaryResponse{
		Token:     invite.Token,
		Email:     invite.Email,
		Role:      invite.Role,
		MaxUses:   invite.MaxUses,
		UseCount:  invite.UseCount,
		ExpiresAt: invite.ExpiresAt,
	})
}

type UserProfileResponse struct {
	*domain.User
	OAuthIdentities []domain.OAuthIdentity `json:"oauth_identities"`
	LibraryIDs      []int64                `json:"library_ids"`
}

func (h *UserHandler) GetMe(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}

	ctx := c.Request().Context()
	user := currentUser
	if h.userService != nil {
		if fresh, err := h.userService.GetByID(ctx, currentUser.ID); err == nil && fresh != nil {
			user = fresh
		}
	}

	identities := []domain.OAuthIdentity{}
	if h.oauthService != nil {
		if list, err := h.oauthService.GetUserIdentities(ctx, user.ID); err == nil && list != nil {
			identities = list
		}
	}

	libraryIDs := []int64{}
	if h.userService != nil {
		if ids, err := h.userService.GetLibraryAccess(ctx, user.ID); err == nil && ids != nil {
			libraryIDs = ids
		}
	}

	return c.JSON(http.StatusOK, UserProfileResponse{
		User:            user,
		OAuthIdentities: identities,
		LibraryIDs:      libraryIDs,
	})
}

type UpdateMeRequest struct {
	Email       *string `json:"email"`
	DisplayName *string `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"`
}

func (h *UserHandler) UpdateMe(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}

	var req UpdateMeRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	updated, err := h.userService.UpdateUser(c.Request().Context(), currentUser.ID, services.UpdateUserParams{
		Email:       req.Email,
		DisplayName: req.DisplayName,
		AvatarURL:   req.AvatarURL,
	})
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, updated)
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (h *UserHandler) ChangePassword(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}

	var req ChangePasswordRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	if err := h.authService.ChangePassword(c.Request().Context(), currentUser.ID, req.CurrentPassword, req.NewPassword); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"message": "Password updated",
	})
}

func (h *UserHandler) GetMyOAuth(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	if h.oauthService == nil {
		return c.JSON(http.StatusOK, []domain.OAuthIdentity{})
	}
	identities, err := h.oauthService.GetUserIdentities(c.Request().Context(), currentUser.ID)
	if err != nil {
		return HandleError(c, err)
	}
	if identities == nil {
		identities = []domain.OAuthIdentity{}
	}
	return c.JSON(http.StatusOK, identities)
}

func (h *UserHandler) StartLinkOAuth(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	if h.oauthService == nil {
		return HandleError(c, domain.ErrOAuthProviderDisabled)
	}

	uid := currentUser.ID
	authURL, err := h.oauthService.GetAuthURL(c.Request().Context(), c.Param("provider"), "", &uid)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"url": authURL,
	})
}

func (h *UserHandler) UnlinkOAuth(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	if h.oauthService == nil {
		return HandleError(c, domain.ErrOAuthProviderDisabled)
	}

	if err := h.oauthService.UnlinkIdentity(c.Request().Context(), currentUser.ID, c.Param("provider")); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *UserHandler) ListAppPasswords(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	list, err := h.authService.ListAppPasswords(c.Request().Context(), currentUser.ID)
	if err != nil {
		return HandleError(c, err)
	}
	if list == nil {
		list = []domain.JellyfinAppPassword{}
	}
	return c.JSON(http.StatusOK, list)
}

type CreateAppPasswordRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (h *UserHandler) CreateAppPassword(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}

	var req CreateAppPasswordRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	created, err := h.authService.CreateAppPassword(c.Request().Context(), currentUser.ID, req.Name, req.Password)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, created)
}

func (h *UserHandler) RevokeAppPassword(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	if err := h.authService.RevokeAppPassword(c.Request().Context(), currentUser.ID, id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *UserHandler) ListMySessions(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	sessions, err := h.userService.ListUserSessions(c.Request().Context(), currentUser.ID)
	if err != nil {
		return HandleError(c, err)
	}
	if sessions == nil {
		sessions = []domain.Session{}
	}
	return c.JSON(http.StatusOK, sessions)
}

func (h *UserHandler) RevokeMySession(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	sessionID := strings.TrimSpace(c.Param("id"))
	if sessionID == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.userService.RevokeSession(c.Request().Context(), currentUser.ID, sessionID, currentUser.IsAdmin()); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *UserHandler) GetMyHistory(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	offset := parseQueryInt(c, "offset", 0)
	limit := parseQueryInt(c, "limit", 50)
	items, total, err := h.activityService.GetUserHistory(c.Request().Context(), currentUser.ID, offset, limit)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.PlaybackHistory{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"items": items,
		"total": total,
	})
}

type AdminUserResponse struct {
	domain.User
	LibraryIDs []int64 `json:"library_ids"`
}

func (h *UserHandler) ListUsers(c echo.Context) error {
	ctx := c.Request().Context()
	users, err := h.userService.ListUsers(ctx)
	if err != nil {
		return HandleError(c, err)
	}
	res := make([]AdminUserResponse, 0, len(users))
	for _, u := range users {
		libIDs, err := h.userService.GetLibraryAccess(ctx, u.ID)
		if err != nil || libIDs == nil {
			libIDs = []int64{}
		}
		res = append(res, AdminUserResponse{
			User:       u,
			LibraryIDs: libIDs,
		})
	}
	return c.JSON(http.StatusOK, res)
}

type AdminCreateUserRequest struct {
	Username    string                  `json:"username"`
	Password    string                  `json:"password"`
	Email       string                  `json:"email"`
	DisplayName string                  `json:"display_name"`
	Role        *int                    `json:"role"`
	Permissions *domain.UserPermissions `json:"permissions"`
	LibraryIDs  []int64                 `json:"library_ids"`
}

func (h *UserHandler) CreateUser(c echo.Context) error {
	var req AdminCreateUserRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	role := domain.RoleUser
	if req.Role != nil {
		role = *req.Role
	}

	created, err := h.userService.CreateUser(c.Request().Context(), services.CreateUserParams{
		Username:    req.Username,
		Password:    req.Password,
		Email:       req.Email,
		DisplayName: req.DisplayName,
		Role:        role,
		Permissions: req.Permissions,
		LibraryIDs:  req.LibraryIDs,
	})
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, created)
}

type AdminUpdateUserRequest struct {
	Email       *string                 `json:"email"`
	DisplayName *string                 `json:"display_name"`
	AvatarURL   *string                 `json:"avatar_url"`
	Role        *int                    `json:"role"`
	IsApproved  *bool                   `json:"is_approved"`
	IsDisabled  *bool                   `json:"is_disabled"`
	Permissions *domain.UserPermissions `json:"permissions"`
}

func (h *UserHandler) UpdateUser(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	var req AdminUpdateUserRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	updated, err := h.userService.UpdateUser(c.Request().Context(), id, services.UpdateUserParams{
		Email:       req.Email,
		DisplayName: req.DisplayName,
		AvatarURL:   req.AvatarURL,
		Role:        req.Role,
		IsApproved:  req.IsApproved,
		IsDisabled:  req.IsDisabled,
		Permissions: req.Permissions,
	})
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, updated)
}

func (h *UserHandler) DeleteUser(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.userService.DeleteUser(c.Request().Context(), id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

type SetUserLibrariesRequest struct {
	AllLibraries bool    `json:"all_libraries"`
	LibraryIDs   []int64 `json:"library_ids"`
}

func (h *UserHandler) SetUserLibraries(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	var req SetUserLibrariesRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	if err := h.userService.SetLibraryAccess(c.Request().Context(), id, req.AllLibraries, req.LibraryIDs); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"message": "Library access updated",
	})
}

func (h *UserHandler) ApproveUser(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	user, err := h.userService.ApproveUser(c.Request().Context(), id)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, user)
}

func (h *UserHandler) ListInvites(c echo.Context) error {
	invites, err := h.userService.ListInvites(c.Request().Context())
	if err != nil {
		return HandleError(c, err)
	}
	if invites == nil {
		invites = []domain.Invite{}
	}
	return c.JSON(http.StatusOK, invites)
}

type CreateInviteRequest struct {
	Email          string                  `json:"email"`
	Role           *int                    `json:"role"`
	Permissions    *domain.UserPermissions `json:"permissions"`
	LibraryIDs     []int64                 `json:"library_ids"`
	MaxUses        int                     `json:"max_uses"`
	ExpiresInHours int                     `json:"expires_in_hours"`
}

func (h *UserHandler) CreateInvite(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	if currentUser == nil {
		return HandleError(c, domain.ErrUnauthorized)
	}
	var req CreateInviteRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	role := domain.RoleUser
	if req.Role != nil {
		role = *req.Role
	}

	invite, err := h.userService.CreateInvite(c.Request().Context(), currentUser.ID, services.CreateInviteParams{
		Email:          req.Email,
		Role:           role,
		Permissions:    req.Permissions,
		LibraryIDs:     req.LibraryIDs,
		MaxUses:        req.MaxUses,
		ExpiresInHours: req.ExpiresInHours,
	})
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, invite)
}

func (h *UserHandler) RevokeInvite(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.userService.RevokeInvite(c.Request().Context(), id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *UserHandler) ListActivity(c echo.Context) error {
	offset := parseQueryInt(c, "offset", 0)
	limit := parseQueryInt(c, "limit", 50)
	items, total, err := h.activityService.ListLogs(c.Request().Context(), offset, limit)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.ActivityLog{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"items": items,
		"total": total,
	})
}

func (h *UserHandler) GetStats(c echo.Context) error {
	days := parseQueryInt(c, "days", 0)
	stats, err := h.activityService.GetStats(c.Request().Context(), days)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, stats)
}

func (h *UserHandler) ListStreamingSessions(c echo.Context) error {
	sessions := h.mediaService.GetAllSessions()
	if sessions == nil {
		sessions = []domain.StreamingSessionInfo{}
	}
	return c.JSON(http.StatusOK, sessions)
}

func (h *UserHandler) StopStreamingSession(c echo.Context) error {
	sessionID := strings.TrimSpace(c.Param("id"))
	if sessionID == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.mediaService.StopSession(sessionID); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
