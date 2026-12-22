package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/handlers"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/services"
)

// --- Shared Mocks ---

type mockAuthService struct {
	loginFunc             func(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error)
	refreshTokenFunc      func(ctx context.Context, refreshToken string) (*domain.TokenPair, error)
	createUserFunc        func(ctx context.Context, currentUser *domain.User, username, password string, permLevel int64, isWizard bool) (*domain.User, error)
	registerFunc          func(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error)
	validateFunc          func(ctx context.Context, tokenString string) (*domain.User, error)
	logoutFunc            func(ctx context.Context, sessionID string) error
	changePasswordFunc    func(ctx context.Context, userID int64, currentPassword, newPassword string) error
	issueTokensFunc       func(ctx context.Context, user *domain.User, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error)
	createAppPasswordFunc func(ctx context.Context, userID int64, name, customPassword string) (*domain.JellyfinAppPasswordCreated, error)
	listAppPasswordsFunc  func(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error)
	revokeAppPasswordFunc func(ctx context.Context, userID int64, appPasswordID int64) error
}

func (m *mockAuthService) Login(ctx context.Context, username, password, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	if m.loginFunc != nil {
		return m.loginFunc(ctx, username, password, device, deviceName, clientName, clientVersion)
	}
	return &domain.TokenPair{AccessToken: "mock-access-token", RefreshToken: "mock-refresh-token"}, nil
}

func (m *mockAuthService) RefreshToken(ctx context.Context, refreshTokenString string) (*domain.TokenPair, error) {
	if m.refreshTokenFunc != nil {
		return m.refreshTokenFunc(ctx, refreshTokenString)
	}
	return &domain.TokenPair{AccessToken: "new-access-token", RefreshToken: "new-refresh-token"}, nil
}

func (m *mockAuthService) CreateUser(ctx context.Context, currentUser *domain.User, username, password string, permLevel int64, isWizardMode bool) (*domain.User, error) {
	if m.createUserFunc != nil {
		return m.createUserFunc(ctx, currentUser, username, password, permLevel, isWizardMode)
	}
	return &domain.User{
		ID:          1,
		UUID:        domain.NewUUID(),
		Username:    username,
		Role:        int(permLevel),
		IsApproved:  true,
		Permissions: domain.DefaultUserPermissions(),
	}, nil
}

func (m *mockAuthService) RegisterWithInvite(ctx context.Context, token, username, password, displayName, email string) (*domain.User, *domain.TokenPair, error) {
	if m.registerFunc != nil {
		return m.registerFunc(ctx, token, username, password, displayName, email)
	}
	return &domain.User{
			ID:          2,
			UUID:        domain.NewUUID(),
			Username:    username,
			DisplayName: displayName,
			Email:       email,
			Role:        domain.RoleUser,
			IsApproved:  true,
			Permissions: domain.DefaultUserPermissions(),
		}, &domain.TokenPair{
			AccessToken:  "reg-access",
			RefreshToken: "reg-refresh",
		}, nil
}

func (m *mockAuthService) ValidateToken(ctx context.Context, tokenString string) (*domain.User, error) {
	if m.validateFunc != nil {
		return m.validateFunc(ctx, tokenString)
	}
	switch tokenString {
	case "admin-token":
		return &domain.User{ID: 1, UUID: "adminuuid", Username: "admin", Role: domain.RoleAdmin, IsApproved: true, Permissions: domain.DefaultUserPermissions(), SessionID: "sess-admin"}, nil
	case "user-token":
		return &domain.User{ID: 2, UUID: "useruuid", Username: "user", Role: domain.RoleUser, IsApproved: true, Permissions: domain.DefaultUserPermissions(), SessionID: "sess-user"}, nil
	case "pending-token":
		return &domain.User{ID: 3, UUID: "penduuid", Username: "pending", Role: domain.RoleUser, IsApproved: false, Permissions: domain.DefaultUserPermissions(), SessionID: "sess-pend"}, nil
	case "disabled-token":
		return nil, domain.ErrAccountDisabled
	default:
		return nil, domain.ErrUnauthorized
	}
}

func (m *mockAuthService) Logout(ctx context.Context, sessionID string) error {
	if m.logoutFunc != nil {
		return m.logoutFunc(ctx, sessionID)
	}
	return nil
}

func (m *mockAuthService) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	if m.changePasswordFunc != nil {
		return m.changePasswordFunc(ctx, userID, currentPassword, newPassword)
	}
	return nil
}

func (m *mockAuthService) IssueTokensForUser(ctx context.Context, user *domain.User, device, deviceName, clientName, clientVersion string) (*domain.TokenPair, error) {
	if m.issueTokensFunc != nil {
		return m.issueTokensFunc(ctx, user, device, deviceName, clientName, clientVersion)
	}
	return &domain.TokenPair{AccessToken: "issued-access", RefreshToken: "issued-refresh"}, nil
}

func (m *mockAuthService) CreateAppPassword(ctx context.Context, userID int64, name, customPassword string) (*domain.JellyfinAppPasswordCreated, error) {
	if m.createAppPasswordFunc != nil {
		return m.createAppPasswordFunc(ctx, userID, name, customPassword)
	}
	return &domain.JellyfinAppPasswordCreated{
		AppPassword: domain.JellyfinAppPassword{
			ID:        10,
			UUID:      domain.NewUUID(),
			UserID:    userID,
			Name:      name,
			CreatedAt: time.Now().UTC(),
		},
		PlaintextPassword: "generated-app-password",
	}, nil
}

func (m *mockAuthService) ListAppPasswords(ctx context.Context, userID int64) ([]domain.JellyfinAppPassword, error) {
	if m.listAppPasswordsFunc != nil {
		return m.listAppPasswordsFunc(ctx, userID)
	}
	return []domain.JellyfinAppPassword{{ID: 10, Name: "Kodi", UserID: userID}}, nil
}

func (m *mockAuthService) RevokeAppPassword(ctx context.Context, userID int64, appPasswordID int64) error {
	if m.revokeAppPasswordFunc != nil {
		return m.revokeAppPasswordFunc(ctx, userID, appPasswordID)
	}
	return nil
}

func (m *mockAuthService) AuthenticateJellyfin(ctx context.Context, usernameOrEmail, password, deviceID, deviceName, clientName, clientVersion, remoteAddr string) (*domain.User, *domain.Session, string, error) {
	return nil, nil, "", nil
}

func (m *mockAuthService) ValidateJellyfinToken(ctx context.Context, token string) (*domain.User, *domain.Session, error) {
	return nil, nil, nil
}

type mockOAuthService struct {
	providers    []domain.OAuthProviderInfo
	authURL      string
	callbackFunc func(ctx context.Context, provider, code, state string) (*services.OAuthCallbackResult, error)
	identities   []domain.OAuthIdentity
	unlinkErr    error
}

func (m *mockOAuthService) ListEnabledProviders() []domain.OAuthProviderInfo {
	return m.providers
}

func (m *mockOAuthService) GetAuthURL(ctx context.Context, provider string, inviteToken string, linkUserID *int64) (string, error) {
	if m.authURL != "" {
		return m.authURL, nil
	}
	return "https://oauth.example/auth?provider=" + provider, nil
}

func (m *mockOAuthService) HandleCallback(ctx context.Context, provider, code, state string) (*services.OAuthCallbackResult, error) {
	if m.callbackFunc != nil {
		return m.callbackFunc(ctx, provider, code, state)
	}
	return &services.OAuthCallbackResult{
		User:   &domain.User{ID: 1, Username: "oauthuser"},
		Tokens: &domain.TokenPair{AccessToken: "at", RefreshToken: "rt"},
	}, nil
}

func (m *mockOAuthService) GetUserIdentities(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error) {
	if m.identities != nil {
		return m.identities, nil
	}
	return []domain.OAuthIdentity{{ID: 1, UserID: userID, Provider: "google", Email: "u@example.com"}}, nil
}

func (m *mockOAuthService) UnlinkIdentity(ctx context.Context, userID int64, provider string) error {
	return m.unlinkErr
}

type mockUserService struct {
	lastSetLibAll bool
	lastSetLibIDs []int64
	lastCreate    *services.CreateUserParams
	lastInvite    *services.CreateInviteParams
	inviteByToken *domain.Invite
	inviteErr     error
}

func (m *mockUserService) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	return &domain.User{
		ID:          id,
		UUID:        "uuid-" + string(rune('0'+id)),
		Username:    "user",
		Role:        domain.RoleUser,
		IsApproved:  id != 3,
		Permissions: domain.DefaultUserPermissions(),
	}, nil
}

func (m *mockUserService) GetByUUID(ctx context.Context, uuid string) (*domain.User, error) {
	return nil, domain.ErrNotFound
}

func (m *mockUserService) ListUsers(ctx context.Context) ([]domain.User, error) {
	return []domain.User{{ID: 1, Username: "admin", Role: domain.RoleAdmin}}, nil
}

func (m *mockUserService) CreateUser(ctx context.Context, params services.CreateUserParams) (*domain.User, error) {
	m.lastCreate = &params
	return &domain.User{ID: 9, Username: params.Username, Role: params.Role, IsApproved: true}, nil
}

func (m *mockUserService) UpdateUser(ctx context.Context, id int64, params services.UpdateUserParams) (*domain.User, error) {
	u := &domain.User{ID: id, Username: "updated"}
	if params.DisplayName != nil {
		u.DisplayName = *params.DisplayName
	}
	if params.IsDisabled != nil {
		u.IsDisabled = *params.IsDisabled
	}
	return u, nil
}

func (m *mockUserService) DeleteUser(ctx context.Context, id int64) error { return nil }

func (m *mockUserService) ApproveUser(ctx context.Context, id int64) (*domain.User, error) {
	return &domain.User{ID: id, Username: "approved", IsApproved: true}, nil
}

func (m *mockUserService) SetLibraryAccess(ctx context.Context, userID int64, allLibraries bool, libraryIDs []int64) error {
	m.lastSetLibAll = allLibraries
	m.lastSetLibIDs = libraryIDs
	return nil
}

func (m *mockUserService) GetLibraryAccess(ctx context.Context, userID int64) ([]int64, error) {
	return []int64{1, 2}, nil
}

func (m *mockUserService) CreateInvite(ctx context.Context, createdBy int64, params services.CreateInviteParams) (*domain.Invite, error) {
	m.lastInvite = &params
	return &domain.Invite{ID: 5, Token: "inv-tok", Role: params.Role, MaxUses: params.MaxUses}, nil
}

func (m *mockUserService) ListInvites(ctx context.Context) ([]domain.Invite, error) {
	return []domain.Invite{{ID: 5, Token: "inv-tok"}}, nil
}

func (m *mockUserService) GetInviteByToken(ctx context.Context, token string) (*domain.Invite, error) {
	if m.inviteErr != nil {
		return nil, m.inviteErr
	}
	if m.inviteByToken != nil {
		return m.inviteByToken, nil
	}
	return &domain.Invite{Token: token, Email: "guest@example.com", Role: domain.RoleUser, MaxUses: 1}, nil
}

func (m *mockUserService) RevokeInvite(ctx context.Context, id int64) error { return nil }

func (m *mockUserService) ListUserSessions(ctx context.Context, userID int64) ([]domain.Session, error) {
	return []domain.Session{{ID: "s1", UserID: userID, SessionType: domain.SessionTypePequod}}, nil
}

func (m *mockUserService) RevokeSession(ctx context.Context, userID int64, sessionID string, isAdmin bool) error {
	return nil
}

func (m *mockUserService) ListActiveJellyfinSessions(ctx context.Context) ([]domain.Session, error) {
	return nil, nil
}

type mockActivityService struct{}

func (m *mockActivityService) Log(ctx context.Context, userID *int64, eventType string, itemID *int64, message, severity, metadata string) {
}

func (m *mockActivityService) ListLogs(ctx context.Context, offset, limit int) ([]domain.ActivityLog, int64, error) {
	return []domain.ActivityLog{{ID: 1, EventType: "auth.login", Message: "Logged in"}}, 1, nil
}

func (m *mockActivityService) StartPlayback(ctx context.Context, userID, itemID int64, clientName, deviceName, playMethod string) (int64, error) {
	return 1, nil
}

func (m *mockActivityService) StopPlayback(ctx context.Context, historyID int64, durationSeconds int64) error {
	return nil
}

func (m *mockActivityService) GetUserHistory(ctx context.Context, userID int64, offset, limit int) ([]domain.PlaybackHistory, int64, error) {
	return []domain.PlaybackHistory{{ID: 1, UserID: userID, ItemID: 10, ItemTitle: "Test Movie"}}, 1, nil
}

func (m *mockActivityService) GetStats(ctx context.Context, days int) (*domain.PlaybackStats, error) {
	return &domain.PlaybackStats{TotalPlays: 42, TotalWatchSeconds: 3600, ActiveUsers: 3}, nil
}

type mockServerService struct {
	FinishedWizard bool
}

func (m *mockServerService) GetServerInfo() (*domain.ServerInformation, error) {
	return &domain.ServerInformation{
		ServerID:         "0123456789abcdef0123456789abcdef",
		ServerName:       "Pequod Test",
		Hostname:         "test-host",
		ServerVersion:    "0.2.0",
		OperatingSystem:  "linux",
		FinishedWizard:   m.FinishedWizard,
		JellyfinBasePath: "/jellyfin",
		RegistrationMode: domain.RegistrationModeInviteOnly,
	}, nil
}

func (m *mockServerService) FinishWizard() error {
	m.FinishedWizard = true
	return nil
}

func (m *mockServerService) IsWizardCompleted() bool {
	return m.FinishedWizard
}

type mockLibraryService struct {
	lastAddedType      string
	lastProgressTicks  int64
	lastRemovedColIDs  []int64
	lastRemovedPlIDs   []int64
	lastQueryFilter    repository.ItemFilter
	lastScanTriggered  int64
}

func (m *mockLibraryService) GetLibraries(ctx context.Context, user *domain.User) ([]domain.MediaLibrary, error) {
	return []domain.MediaLibrary{{ID: 1, UUID: "libuuid1", Name: "Movies", DevicePath: "/movies", MediaType: "movies"}}, nil
}

func (m *mockLibraryService) GetAllLibraries(ctx context.Context) ([]domain.MediaLibrary, error) {
	return m.GetLibraries(ctx, nil)
}

func (m *mockLibraryService) GetLibrary(ctx context.Context, id int64) (*domain.MediaLibrary, error) {
	return &domain.MediaLibrary{ID: id, Name: "Movies"}, nil
}

func (m *mockLibraryService) AddLibrary(ctx context.Context, currentUser *domain.User, name, path, mediaType, description string) (*domain.MediaLibrary, error) {
	m.lastAddedType = mediaType
	return &domain.MediaLibrary{ID: 1, UUID: "libuuid1", Name: name, DevicePath: path, MediaType: mediaType, Description: description}, nil
}

func (m *mockLibraryService) UpdateLibrary(ctx context.Context, id int64, name, description *string, scanEnabled *bool) (*domain.MediaLibrary, error) {
	return &domain.MediaLibrary{ID: id, Name: *name}, nil
}

func (m *mockLibraryService) DeleteLibrary(ctx context.Context, id int64) error { return nil }

func (m *mockLibraryService) TriggerScan(ctx context.Context, id int64) error {
	m.lastScanTriggered = id
	return nil
}

func (m *mockLibraryService) ListFolders(directory string) ([]domain.FolderItem, error) {
	return []domain.FolderItem{{Name: "Movies", Path: "/media/Movies"}}, nil
}

func (m *mockLibraryService) GetLibraryByUUID(ctx context.Context, user *domain.User, libUUID string) (*domain.MediaLibrary, error) {
	return nil, nil
}

func (m *mockLibraryService) QueryItems(ctx context.Context, user *domain.User, filter repository.ItemFilter) ([]domain.MediaItem, int64, error) {
	m.lastQueryFilter = filter
	return []domain.MediaItem{{ID: 10, UUID: "item10", Title: "Dune", MediaType: "movie"}}, 1, nil
}

func (m *mockLibraryService) GetItem(ctx context.Context, user *domain.User, itemID int64) (*domain.MediaItem, error) {
	return &domain.MediaItem{ID: itemID, UUID: "item10", Title: "Dune", MediaType: "movie"}, nil
}

func (m *mockLibraryService) GetItemByUUID(ctx context.Context, user *domain.User, itemUUID string) (*domain.MediaItem, error) {
	return nil, nil
}

func (m *mockLibraryService) GetChildren(ctx context.Context, user *domain.User, parentID int64) ([]domain.MediaItem, error) {
	return []domain.MediaItem{{ID: 11, Title: "Season 1", MediaType: "season"}}, nil
}

func (m *mockLibraryService) GetSeasons(ctx context.Context, user *domain.User, seriesID int64) ([]domain.MediaItem, error) {
	return nil, nil
}

func (m *mockLibraryService) GetEpisodes(ctx context.Context, user *domain.User, seriesID int64, seasonNumber *int) ([]domain.MediaItem, error) {
	return nil, nil
}

func (m *mockLibraryService) GetContinueWatching(ctx context.Context, user *domain.User, limit int) ([]domain.MediaItem, error) {
	return []domain.MediaItem{{ID: 10, Title: "Dune"}}, nil
}

func (m *mockLibraryService) GetNextUp(ctx context.Context, user *domain.User, seriesID *int64, limit int) ([]domain.MediaItem, error) {
	return []domain.MediaItem{{ID: 12, Title: "Episode 2"}}, nil
}

func (m *mockLibraryService) GetLatest(ctx context.Context, user *domain.User, libraryID *int64, limit int) ([]domain.MediaItem, error) {
	return []domain.MediaItem{{ID: 10, Title: "Dune"}}, nil
}

func (m *mockLibraryService) GetGenres(ctx context.Context, user *domain.User, libraryID *int64) ([]string, error) {
	return []string{"Sci-Fi"}, nil
}

func (m *mockLibraryService) UpdateProgress(ctx context.Context, user *domain.User, itemID int64, positionTicks int64) (*domain.UserMediaState, error) {
	m.lastProgressTicks = positionTicks
	return &domain.UserMediaState{UserID: user.ID, ItemID: itemID, PositionTicks: positionTicks}, nil
}

func (m *mockLibraryService) SetPlayed(ctx context.Context, user *domain.User, itemID int64, played bool) (*domain.UserMediaState, error) {
	return &domain.UserMediaState{UserID: user.ID, ItemID: itemID, Played: played}, nil
}

func (m *mockLibraryService) SetFavorite(ctx context.Context, user *domain.User, itemID int64, favorite bool) (*domain.UserMediaState, error) {
	return &domain.UserMediaState{UserID: user.ID, ItemID: itemID, IsFavorite: favorite}, nil
}

func (m *mockLibraryService) CreateCollection(ctx context.Context, user *domain.User, name, overview string, itemIDs []int64) (*domain.Collection, error) {
	return &domain.Collection{ID: 1, UUID: "col1", Name: name, Overview: overview}, nil
}

func (m *mockLibraryService) ListCollections(ctx context.Context) ([]domain.Collection, error) {
	return []domain.Collection{{ID: 1, Name: "Favorites"}}, nil
}

func (m *mockLibraryService) GetCollection(ctx context.Context, user *domain.User, id int64) (*domain.Collection, []domain.MediaItem, error) {
	return &domain.Collection{ID: id, Name: "Favorites"}, []domain.MediaItem{{ID: 10, Title: "Dune"}}, nil
}

func (m *mockLibraryService) GetCollectionByUUID(ctx context.Context, user *domain.User, colUUID string) (*domain.Collection, []domain.MediaItem, error) {
	return nil, nil, nil
}

func (m *mockLibraryService) DeleteCollection(ctx context.Context, user *domain.User, id int64) error {
	return nil
}

func (m *mockLibraryService) AddCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	return nil
}

func (m *mockLibraryService) RemoveCollectionItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	m.lastRemovedColIDs = itemIDs
	return nil
}

func (m *mockLibraryService) CreatePlaylist(ctx context.Context, user *domain.User, name, mediaType string, itemIDs []int64) (*domain.Playlist, error) {
	return &domain.Playlist{ID: 1, UUID: "pl1", Name: name, MediaType: mediaType}, nil
}

func (m *mockLibraryService) ListPlaylists(ctx context.Context, user *domain.User) ([]domain.Playlist, error) {
	return []domain.Playlist{{ID: 1, Name: "Weekend"}}, nil
}

func (m *mockLibraryService) GetPlaylist(ctx context.Context, user *domain.User, id int64) (*domain.Playlist, []domain.MediaItem, error) {
	return &domain.Playlist{ID: id, Name: "Weekend"}, []domain.MediaItem{{ID: 10, Title: "Dune"}}, nil
}

func (m *mockLibraryService) GetPlaylistByUUID(ctx context.Context, user *domain.User, plUUID string) (*domain.Playlist, []domain.MediaItem, error) {
	return nil, nil, nil
}

func (m *mockLibraryService) DeletePlaylist(ctx context.Context, user *domain.User, id int64) error {
	return nil
}

func (m *mockLibraryService) AddPlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	return nil
}

func (m *mockLibraryService) RemovePlaylistItems(ctx context.Context, user *domain.User, id int64, itemIDs []int64) error {
	m.lastRemovedPlIDs = itemIDs
	return nil
}

type mockMediaService struct {
	lastTemplate       string
	lastSubIndex       int
	lastSubFormat      string
	playbackErr        error
	sessionAccessErr   error
	stopSessionErr     error
	directPlayPath     string
	streamFilePath     string
	stoppedSessionID   string
	checkedSessionID   string
	checkedMediaID     int64
}

func (m *mockMediaService) StartReaper(ctx context.Context) {}
func (m *mockMediaService) StopAllSessions()               {}

func (m *mockMediaService) CheckSessionAccess(sessionID string, user *domain.User, mediaID int64) error {
	m.checkedSessionID = sessionID
	m.checkedMediaID = mediaID
	return m.sessionAccessErr
}

func (m *mockMediaService) GetPlaybackInfo(ctx context.Context, user *domain.User, req services.PlaybackRequest) (*domain.PlaybackInfoResponse, error) {
	if m.playbackErr != nil {
		return nil, m.playbackErr
	}
	return &domain.PlaybackInfoResponse{
		SessionID:  "transcode-sess-1",
		MediaID:    "10",
		MediaUUID:  "item10",
		PlayMethod: "Transcode",
		StreamURL:  "/api/v1/media/10/streams/transcode-sess-1/master.m3u8",
	}, nil
}

func (m *mockMediaService) GetMasterPlaylist(sessionID string, segmentURLTemplate string) (string, error) {
	m.lastTemplate = segmentURLTemplate
	seg0 := strings.ReplaceAll(segmentURLTemplate, "{segment}", "0")
	return "#EXTM3U\n#EXTINF:2.000000,\n" + seg0 + "\n#EXT-X-ENDLIST\n", nil
}

func (m *mockMediaService) GetStreamFile(sessionID string, segmentNo int64) (string, error) {
	return m.streamFilePath, nil
}

func (m *mockMediaService) GetDirectPlayFilePath(ctx context.Context, user *domain.User, mediaID int64) (string, error) {
	return m.directPlayPath, nil
}

func (m *mockMediaService) GetSubtitleContent(ctx context.Context, user *domain.User, mediaID int64, streamIndex int, targetFormat string) ([]byte, string, error) {
	m.lastSubIndex = streamIndex
	m.lastSubFormat = targetFormat
	return []byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nHello\n"), "text/vtt; charset=utf-8", nil
}

func (m *mockMediaService) StopSession(sessionID string) error {
	if m.stopSessionErr != nil {
		return m.stopSessionErr
	}
	m.stoppedSessionID = sessionID
	return nil
}

func (m *mockMediaService) StopUserSession(sessionID string, user *domain.User) error {
	if m.stopSessionErr != nil {
		return m.stopSessionErr
	}
	m.stoppedSessionID = sessionID
	return nil
}

func (m *mockMediaService) StopDeviceSessions(userID int64, deviceID string) {}

func (m *mockMediaService) GetAllSessions() []domain.StreamingSessionInfo {
	return []domain.StreamingSessionInfo{{SessionID: "transcode-sess-1", MediaID: "10", PlayMethod: "Transcode"}}
}

type mockImageService struct{}

func (m *mockImageService) CacheRemoteArtwork(ctx context.Context, itemID int64, artworkType, sourceURL string) (*domain.Artwork, error) {
	return nil, nil
}
func (m *mockImageService) IndexLocalArtwork(ctx context.Context, itemID int64, artworkType, localPath string) (*domain.Artwork, error) {
	return nil, nil
}
func (m *mockImageService) GenerateVideoThumbnail(ctx context.Context, itemID int64, videoPath string) (*domain.Artwork, error) {
	return nil, nil
}
func (m *mockImageService) GetImage(ctx context.Context, itemID int64, artworkType string, maxWidth, maxHeight, quality int) ([]byte, string, string, error) {
	return []byte{0xff, 0xd8, 0xff, 0xd9}, "image/jpeg", "etag123", nil
}
func (m *mockImageService) GetPrimaryArtworkTag(ctx context.Context, itemID int64) string {
	return "etag123"
}

func setupTestRouter(t *testing.T, wizardDone bool) (*echo.Echo, *mockServerService, *mockUserService, *mockLibraryService, *mockMediaService, *bool) {
	t.Helper()
	e := echo.New()
	authSvc := &mockAuthService{}
	oauthSvc := &mockOAuthService{}
	userSvc := &mockUserService{}
	actSvc := &mockActivityService{}
	srvSvc := &mockServerService{FinishedWizard: wizardDone}
	libSvc := &mockLibraryService{}
	mediaSvc := &mockMediaService{}
	imgSvc := &mockImageService{}

	extraCalled := false
	handlers.RegisterRoutes(handlers.RouteConfig{
		Echo:           e,
		AuthHandler:    handlers.NewAuthHandler(authSvc, oauthSvc, srvSvc),
		UserHandler:    handlers.NewUserHandler(userSvc, authSvc, oauthSvc, actSvc, mediaSvc),
		ServerHandler:  handlers.NewServerHandler(authSvc, srvSvc, libSvc),
		LibraryHandler: handlers.NewLibraryHandler(libSvc),
		MediaHandler:   handlers.NewMediaHandler(mediaSvc, imgSvc, libSvc),
		AuthMiddleware: middleware.NewAuthMiddleware(authSvc, srvSvc),
		RegisterExtraRoutes: func(e *echo.Echo) {
			extraCalled = true
		},
	})
	return e, srvSvc, userSvc, libSvc, mediaSvc, &extraCalled
}

func TestRouter_WizardAndServer(t *testing.T) {
	e, srvSvc, _, libSvc, _, extraCalled := setupTestRouter(t, false)
	if !*extraCalled {
		t.Fatal("expected RegisterExtraRoutes callback to be invoked")
	}

	// Legacy unprefixed routes must be dropped (404)
	for _, legacyPath := range []string{"/server/information", "/auth/login", "/wizard/get-first-user"} {
		req := httptest.NewRequest(http.MethodGet, legacyPath, nil)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected legacy route %s to be dropped, got %d", legacyPath, rec.Code)
		}
	}

	// GET /api/v1/server/info
	req := httptest.NewRequest(http.MethodGet, "/api/v1/server/info", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Pequod Test") {
		t.Fatalf("GET /api/v1/server/info failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/v1/wizard/setup (with optional library)
	setupBody, _ := json.Marshal(map[string]interface{}{
		"username": "admin",
		"password": "password123",
		"library": map[string]string{
			"name":       "Movies",
			"path":       "/media/movies",
			"media_type": "movies",
		},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wizard/setup", bytes.NewReader(setupBody))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/wizard/setup failed: %d %s", rec.Code, rec.Body.String())
	}
	if libSvc.lastAddedType != "movies" {
		t.Fatalf("expected library media_type 'movies', got %q", libSvc.lastAddedType)
	}
	var setupResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &setupResp)
	if setupResp["user"] == nil || setupResp["library"] == nil || setupResp["tokens"] == nil {
		t.Fatalf("expected user, library, tokens in wizard setup response, got %v", setupResp)
	}

	// POST /api/v1/wizard/finish
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wizard/finish", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !srvSvc.FinishedWizard {
		t.Fatalf("POST /api/v1/wizard/finish failed: %d", rec.Code)
	}

	// Wizard setup blocked after finish
	req = httptest.NewRequest(http.MethodPost, "/api/v1/wizard/setup", bytes.NewReader(setupBody))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /wizard/setup after finish, got %d", rec.Code)
	}
}

func TestRouter_UserMeAndAdmin(t *testing.T) {
	e, _, userSvc, _, mediaSvc, _ := setupTestRouter(t, true)

	// Unapproved user can access GET /api/v1/users/me
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer pending-token")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /users/me for pending user, got %d %s", rec.Code, rec.Body.String())
	}
	var meResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &meResp)
	if meResp["oauth_identities"] == nil || meResp["library_ids"] == nil {
		t.Fatalf("expected oauth_identities and library_ids in /users/me, got %v", meResp)
	}

	// Unapproved user blocked from Jellyfin app passwords (RequireApprovedAuth)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/me/jellyfin-passwords", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer pending-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for pending user on app passwords, got %d", rec.Code)
	}

	// Approved user can create & revoke Jellyfin app passwords
	apBody, _ := json.Marshal(map[string]string{"name": "Apple TV"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users/me/jellyfin-passwords", bytes.NewReader(apBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "generated-app-password") {
		t.Fatalf("expected 201 with plaintext password, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/users/me/jellyfin-passwords/10", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on revoke app password, got %d", rec.Code)
	}

	// OAuth account linking start
	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/me/oauth/google/start", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "url") {
		t.Fatalf("expected 200 with url for OAuth link start, got %d %s", rec.Code, rec.Body.String())
	}

	// User watch history
	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/me/history?offset=0&limit=10", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Test Movie") {
		t.Fatalf("expected 200 history, got %d %s", rec.Code, rec.Body.String())
	}

	// Non-admin blocked from /api/v1/admin/users
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", rec.Code)
	}

	// Admin lists users including library_ids
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on GET /admin/users, got %d %s", rec.Code, rec.Body.String())
	}
	var adminUsers []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &adminUsers); err != nil || len(adminUsers) == 0 {
		t.Fatalf("expected non-empty admin users list, got err=%v body=%s", err, rec.Body.String())
	}
	if adminUsers[0]["library_ids"] == nil {
		t.Fatalf("expected library_ids in /api/v1/admin/users response, got %v", adminUsers[0])
	}

	// Admin creates user (defaults to RoleUser when role omitted)
	cuBody, _ := json.Marshal(map[string]string{"username": "newbie", "password": "password123"})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users", bytes.NewReader(cuBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || userSvc.lastCreate == nil || userSvc.lastCreate.Role != domain.RoleUser {
		t.Fatalf("expected 201 and RoleUser default, got %d %+v", rec.Code, userSvc.lastCreate)
	}

	// Admin sets library ACL
	aclBody, _ := json.Marshal(map[string]interface{}{"all_libraries": false, "library_ids": []int64{1, 3}})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/users/2/libraries", bytes.NewReader(aclBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || userSvc.lastSetLibAll || len(userSvc.lastSetLibIDs) != 2 {
		t.Fatalf("expected 200 ACL update, got %d all=%v ids=%v", rec.Code, userSvc.lastSetLibAll, userSvc.lastSetLibIDs)
	}

	// Admin approve, invites, activity, stats, streaming sessions
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/3/approve", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on approve, got %d", rec.Code)
	}

	invBody, _ := json.Marshal(map[string]interface{}{"max_uses": 3, "expires_in_hours": 24})
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/invites", bytes.NewReader(invBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create invite, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/invites/inv-tok", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "guest@example.com") {
		t.Fatalf("expected 200 invite summary, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/activity", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "auth.login") {
		t.Fatalf("expected 200 activity logs, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/stats?days=30", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "42") {
		t.Fatalf("expected 200 stats, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/streaming/sessions", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "transcode-sess-1") {
		t.Fatalf("expected 200 streaming sessions, got %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/streaming/sessions/transcode-sess-1", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || mediaSvc.stoppedSessionID != "transcode-sess-1" {
		t.Fatalf("expected 204 stop streaming session, got %d %q", rec.Code, mediaSvc.stoppedSessionID)
	}
}

func TestRouter_LibrariesItemsCollectionsPlaylists(t *testing.T) {
	e, _, _, libSvc, _, _ := setupTestRouter(t, true)

	// POST /api/v1/libraries accepts "type" alias as well as "media_type"
	body, _ := json.Marshal(map[string]string{"name": "TV", "path": "/tv", "type": "series"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/libraries", bytes.NewReader(body))
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || libSvc.lastAddedType != "series" {
		t.Fatalf("expected 201 with type alias 'series', got %d %q", rec.Code, libSvc.lastAddedType)
	}

	// POST /api/v1/libraries/1/scan -> 202
	req = httptest.NewRequest(http.MethodPost, "/api/v1/libraries/1/scan", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer admin-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || libSvc.lastScanTriggered != 1 {
		t.Fatalf("expected 202 scan, got %d", rec.Code)
	}

	// GET /api/v1/items?q=dune&media_type=movie,series
	req = httptest.NewRequest(http.MethodGet, "/api/v1/items?q=dune&media_type=movie,series&recursive=true", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || libSvc.lastQueryFilter.SearchTerm != "dune" || len(libSvc.lastQueryFilter.MediaTypes) != 2 {
		t.Fatalf("expected 200 query items, got %d filter=%+v", rec.Code, libSvc.lastQueryFilter)
	}

	// PUT /api/v1/items/10/progress with position_seconds
	progBody, _ := json.Marshal(map[string]float64{"position_seconds": 12.5})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/items/10/progress", bytes.NewReader(progBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || libSvc.lastProgressTicks != 125_000_000 {
		t.Fatalf("expected 200 and 125000000 ticks, got %d %d", rec.Code, libSvc.lastProgressTicks)
	}

	// DELETE /api/v1/collections/:id/items with JSON body
	delBody, _ := json.Marshal(map[string][]int64{"item_ids": {10, 20}})
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/collections/1/items", bytes.NewReader(delBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || len(libSvc.lastRemovedColIDs) != 2 {
		t.Fatalf("expected 204 and 2 removed collection items, got %d %v", rec.Code, libSvc.lastRemovedColIDs)
	}

	// DELETE /api/v1/playlists/:id/items with ?ids=1,2 fallback
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/playlists/1/items?ids=1,2", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || len(libSvc.lastRemovedPlIDs) != 2 {
		t.Fatalf("expected 204 and 2 removed playlist items, got %d %v", rec.Code, libSvc.lastRemovedPlIDs)
	}
}

func TestRouter_StreamingSubtitlesImages(t *testing.T) {
	e, _, _, _, mediaSvc, _ := setupTestRouter(t, true)

	tmpDir := t.TempDir()
	directFile := filepath.Join(tmpDir, "movie.mp4")
	if err := os.WriteFile(directFile, []byte("0123456789abcdef"), 0644); err != nil {
		t.Fatal(err)
	}
	mediaSvc.directPlayPath = directFile

	segFile := filepath.Join(tmpDir, "master0.ts")
	if err := os.WriteFile(segFile, []byte("ts-segment-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	mediaSvc.streamFilePath = segFile

	// 1. POST /api/v1/media/:id/playback
	pbBody, _ := json.Marshal(map[string]interface{}{"play_method": "Transcode"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/10/playback", bytes.NewReader(pbBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "transcode-sess-1") {
		t.Fatalf("expected 200 playback info, got %d %s", rec.Code, rec.Body.String())
	}

	// ErrTranscodingForbidden -> 403
	mediaSvc.playbackErr = domain.ErrTranscodingForbidden
	req = httptest.NewRequest(http.MethodPost, "/api/v1/media/10/playback", bytes.NewReader(pbBody))
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for ErrTranscodingForbidden, got %d", rec.Code)
	}
	mediaSvc.playbackErr = nil

	// 2. GET /api/v1/media/:id/streams/:sessionId/master.m3u8?token=... forwards escaped token & uses {segment}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/streams/sess1/master.m3u8?token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 master.m3u8, got %d %s", rec.Code, rec.Body.String())
	}
	if mediaSvc.checkedSessionID != "sess1" || mediaSvc.checkedMediaID != 10 {
		t.Fatalf("expected CheckSessionAccess(sess1, 10), got (%q, %d)", mediaSvc.checkedSessionID, mediaSvc.checkedMediaID)
	}
	if mediaSvc.lastTemplate != "/api/v1/media/10/streams/sess1/{segment}/stream.ts?token=user-token" {
		t.Fatalf("unexpected template passed to GetMasterPlaylist: %q", mediaSvc.lastTemplate)
	}
	if !strings.Contains(rec.Body.String(), "/api/v1/media/10/streams/sess1/0/stream.ts?token=user-token") {
		t.Fatalf("expected segment URL with token in playlist, got:\n%s", rec.Body.String())
	}

	// Session access denied -> 403 on master.m3u8 and stream.ts
	mediaSvc.sessionAccessErr = domain.ErrForbidden
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/streams/sess1/master.m3u8?token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when CheckSessionAccess denies master.m3u8, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/streams/sess1/0/stream.ts?token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when CheckSessionAccess denies stream.ts, got %d", rec.Code)
	}
	mediaSvc.sessionAccessErr = nil

	// 3. GET /api/v1/media/:id/streams/:sessionId/0/stream.ts?token=...
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/streams/sess1/0/stream.ts?token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ts-segment-bytes" {
		t.Fatalf("expected 200 ts segment, got %d %q", rec.Code, rec.Body.String())
	}

	// DELETE /api/v1/media/streams/:sessionId enforces StopUserSession
	mediaSvc.stopSessionErr = domain.ErrForbidden
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/media/streams/sess1", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when StopUserSession denies stop, got %d", rec.Code)
	}
	mediaSvc.stopSessionErr = nil
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/media/streams/sess1", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer user-token")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || mediaSvc.stoppedSessionID != "sess1" {
		t.Fatalf("expected 204 and stoppedSessionID sess1, got %d %q", rec.Code, mediaSvc.stoppedSessionID)
	}

	// 4. GET /api/v1/media/:id/direct/:fileName with Range header -> 206 Partial Content
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/direct/movie.mp4?token=user-token", nil)
	req.Header.Set("Range", "bytes=0-4")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "01234" {
		t.Fatalf("expected 206 '01234', got %d %q", rec.Code, rec.Body.String())
	}

	// 5. Echo v4 subtitle routing: "0.vtt" and "1?format=srt"
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/subtitles/0.vtt?token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || mediaSvc.lastSubIndex != 0 || mediaSvc.lastSubFormat != "vtt" {
		t.Fatalf("expected 200 subtitle 0.vtt, got %d idx=%d fmt=%s", rec.Code, mediaSvc.lastSubIndex, mediaSvc.lastSubFormat)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/subtitles/1?format=srt&token=user-token", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || mediaSvc.lastSubIndex != 1 || mediaSvc.lastSubFormat != "srt" {
		t.Fatalf("expected 200 subtitle 1?format=srt, got %d idx=%d fmt=%s", rec.Code, mediaSvc.lastSubIndex, mediaSvc.lastSubFormat)
	}

	// 6. GET /api/v1/media/:id/images/:type (public, ETag, Cache-Control, 304)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/images/primary?maxWidth=300&quality=80", nil)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 image, got %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" || rec.Header().Get("Cache-Control") == "" {
		t.Fatalf("expected ETag and Cache-Control headers, got ETag=%q CC=%q", etag, rec.Header().Get("Cache-Control"))
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/10/images/primary?maxWidth=300&quality=80", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified for matching ETag, got %d", rec.Code)
	}
}
