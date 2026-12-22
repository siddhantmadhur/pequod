package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

const oauthStateTTL = 10 * time.Minute

type OAuthService interface {
	ListEnabledProviders() []domain.OAuthProviderInfo
	GetAuthURL(ctx context.Context, provider string, inviteToken string, linkUserID *int64) (string, error)
	HandleCallback(ctx context.Context, provider, code, state string) (*OAuthCallbackResult, error)
	GetUserIdentities(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error)
	UnlinkIdentity(ctx context.Context, userID int64, provider string) error
}

type OAuthCallbackResult struct {
	User            *domain.User      `json:"user"`
	Tokens          *domain.TokenPair `json:"tokens,omitempty"`
	PendingApproval bool              `json:"pending_approval"`
	Linked          bool              `json:"linked"`
}

type OAuthProviderEndpoints struct {
	AuthURL     string
	TokenURL    string
	UserInfoURL string
	EmailsURL   string
}

type oauthStateEntry struct {
	Provider    string
	InviteToken string
	LinkUserID  *int64
	ExpiresAt   time.Time
}

type oauthService struct {
	cfg         *config.Config
	userRepo    repository.UserRepository
	oauthRepo   repository.OAuthRepository
	inviteRepo  repository.InviteRepository
	authSvc     AuthService
	activitySvc ActivityService
	httpClient  *http.Client
	overrides   map[string]OAuthProviderEndpoints

	mu        sync.Mutex
	states    map[string]oauthStateEntry
	oidcCache map[string]OAuthProviderEndpoints
}

func NewOAuthService(
	cfg *config.Config,
	userRepo repository.UserRepository,
	oauthRepo repository.OAuthRepository,
	inviteRepo repository.InviteRepository,
	authSvc AuthService,
	activitySvc ActivityService,
) OAuthService {
	return NewOAuthServiceWithClient(cfg, userRepo, oauthRepo, inviteRepo, authSvc, activitySvc, nil, nil)
}

func NewOAuthServiceWithClient(
	cfg *config.Config,
	userRepo repository.UserRepository,
	oauthRepo repository.OAuthRepository,
	inviteRepo repository.InviteRepository,
	authSvc AuthService,
	activitySvc ActivityService,
	httpClient *http.Client,
	overrides map[string]OAuthProviderEndpoints,
) OAuthService {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &oauthService{
		cfg:         cfg,
		userRepo:    userRepo,
		oauthRepo:   oauthRepo,
		inviteRepo:  inviteRepo,
		authSvc:     authSvc,
		activitySvc: activitySvc,
		httpClient:  httpClient,
		overrides:   overrides,
		states:      make(map[string]oauthStateEntry),
		oidcCache:   make(map[string]OAuthProviderEndpoints),
	}
}

func (s *oauthService) ListEnabledProviders() []domain.OAuthProviderInfo {
	return enabledOAuthProviderInfos(s.cfg)
}

func (s *oauthService) GetAuthURL(ctx context.Context, provider string, inviteToken string, linkUserID *int64) (string, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	oauthCfg, _, err := s.resolveProvider(ctx, p)
	if err != nil {
		return "", err
	}

	state, err := randomHex(32)
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	var linkIDCopy *int64
	if linkUserID != nil {
		v := *linkUserID
		linkIDCopy = &v
	}

	s.mu.Lock()
	for k, entry := range s.states {
		if now.After(entry.ExpiresAt) {
			delete(s.states, k)
		}
	}
	s.states[state] = oauthStateEntry{
		Provider:    p,
		InviteToken: strings.TrimSpace(inviteToken),
		LinkUserID:  linkIDCopy,
		ExpiresAt:   now.Add(oauthStateTTL),
	}
	s.mu.Unlock()

	return oauthCfg.AuthCodeURL(state), nil
}

func (s *oauthService) HandleCallback(ctx context.Context, provider, code, state string) (*OAuthCallbackResult, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)

	if state == "" {
		return nil, domain.ErrUnauthorized
	}

	s.mu.Lock()
	entry, ok := s.states[state]
	if ok {
		delete(s.states, state)
	}
	s.mu.Unlock()

	now := time.Now().UTC()
	if !ok || entry.Provider != p || now.After(entry.ExpiresAt) {
		return nil, domain.ErrUnauthorized
	}

	if code == "" {
		return nil, domain.ErrInvalidInput
	}

	oauthCfg, ep, err := s.resolveProvider(ctx, p)
	if err != nil {
		return nil, err
	}

	exchangeCtx := context.WithValue(ctx, oauth2.HTTPClient, s.httpClient)
	token, err := oauthCfg.Exchange(exchangeCtx, code)
	if err != nil {
		return nil, fmt.Errorf("%w: oauth token exchange failed: %v", domain.ErrUnauthorized, err)
	}

	profile, err := s.fetchUserProfile(ctx, p, ep, token.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to fetch oauth user profile: %v", domain.ErrUnauthorized, err)
	}
	if profile.ProviderUserID == "" {
		return nil, domain.ErrUnauthorized
	}

	// Flow 1: Authenticated account linking
	if entry.LinkUserID != nil {
		return s.handleLinkCallback(ctx, p, *entry.LinkUserID, profile)
	}

	// Flow 2: Existing linked identity login
	existing, err := s.oauthRepo.GetByProviderUser(ctx, p, profile.ProviderUserID)
	if err == nil && existing != nil {
		user, err := s.userRepo.GetByID(ctx, existing.UserID)
		if err != nil {
			return nil, err
		}
		if user.IsDisabled {
			return nil, domain.ErrAccountDisabled
		}
		if !user.IsApproved {
			return &OAuthCallbackResult{
				User:            user,
				PendingApproval: true,
			}, nil
		}

		tokens, err := s.authSvc.IssueTokensForUser(ctx, user, "web", "Browser", "Pequod Web", "1.0")
		if err != nil {
			return nil, err
		}
		s.logActivity(ctx, &user.ID, "oauth.login", fmt.Sprintf("User %s logged in via %s", user.Username, p), "info", "")
		return &OAuthCallbackResult{
			User:   user,
			Tokens: tokens,
		}, nil
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	// Flow 3: Invite-based OAuth signup
	if entry.InviteToken != "" {
		return s.handleInviteSignup(ctx, p, entry.InviteToken, profile)
	}

	// Flow 4: Uninvited signup depends on RegistrationMode
	if s.cfg.RegistrationMode == domain.RegistrationModeApprovalRequired {
		username := s.generateUniqueUsername(ctx, profile, p)
		createdUser, err := s.userRepo.Create(ctx, &domain.User{
			UUID:         domain.NewUUID(),
			Username:     username,
			Email:        profile.Email,
			DisplayName:  profile.DisplayName,
			AvatarURL:    profile.AvatarURL,
			PasswordHash: nil,
			Role:         domain.RoleUser,
			IsApproved:   false,
			IsDisabled:   false,
			Permissions:  domain.DefaultUserPermissions(),
			CreatedAt:    now,
			UpdatedAt:    now,
		})
		if err != nil {
			return nil, err
		}

		if _, err := s.oauthRepo.Create(ctx, &domain.OAuthIdentity{
			UserID:         createdUser.ID,
			Provider:       p,
			ProviderUserID: profile.ProviderUserID,
			Email:          profile.Email,
			DisplayName:    profile.DisplayName,
			AvatarURL:      profile.AvatarURL,
			CreatedAt:      now,
		}); err != nil {
			return nil, err
		}

		s.logActivity(ctx, &createdUser.ID, "oauth.pending_approval", fmt.Sprintf("User %s signed up via %s and is pending approval", createdUser.Username, p), "info", "")
		return &OAuthCallbackResult{
			User:            createdUser,
			PendingApproval: true,
		}, nil
	}

	// Default ("invite_only"): reject uninvited signup
	return nil, domain.ErrInvalidInvite
}

func (s *oauthService) handleLinkCallback(ctx context.Context, provider string, userID int64, profile *oauthUserProfile) (*OAuthCallbackResult, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.IsDisabled {
		return nil, domain.ErrAccountDisabled
	}

	existing, err := s.oauthRepo.GetByProviderUser(ctx, provider, profile.ProviderUserID)
	if err == nil && existing != nil {
		if existing.UserID != userID {
			return nil, domain.ErrUserAlreadyExists
		}
		return &OAuthCallbackResult{
			User:   user,
			Linked: true,
		}, nil
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	userIdents, err := s.oauthRepo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, ident := range userIdents {
		if ident.Provider == provider {
			return nil, domain.ErrUserAlreadyExists
		}
	}

	if _, err := s.oauthRepo.Create(ctx, &domain.OAuthIdentity{
		UserID:         userID,
		Provider:       provider,
		ProviderUserID: profile.ProviderUserID,
		Email:          profile.Email,
		DisplayName:    profile.DisplayName,
		AvatarURL:      profile.AvatarURL,
		CreatedAt:      time.Now().UTC(),
	}); err != nil {
		return nil, err
	}

	s.logActivity(ctx, &userID, "oauth.linked", fmt.Sprintf("User %s linked %s account", user.Username, provider), "info", "")
	return &OAuthCallbackResult{
		User:   user,
		Linked: true,
	}, nil
}

func (s *oauthService) handleInviteSignup(ctx context.Context, provider, inviteToken string, profile *oauthUserProfile) (*OAuthCallbackResult, error) {
	if s.inviteRepo == nil {
		return nil, domain.ErrInvalidInvite
	}
	invite, err := s.inviteRepo.GetByToken(ctx, inviteToken)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrInvalidInvite
		}
		return nil, err
	}

	now := time.Now().UTC()
	if invite.ExpiresAt != nil && now.After(*invite.ExpiresAt) {
		return nil, domain.ErrInviteExpired
	}
	if invite.MaxUses > 0 && invite.UseCount >= invite.MaxUses {
		return nil, domain.ErrInviteExpired
	}
	if invite.Email != "" && !strings.EqualFold(strings.TrimSpace(profile.Email), strings.TrimSpace(invite.Email)) {
		return nil, domain.ErrInvalidInvite
	}

	if err := s.inviteRepo.IncrementUseCount(ctx, invite.ID); err != nil {
		return nil, err
	}

	username := s.generateUniqueUsername(ctx, profile, provider)
	createdUser, err := s.userRepo.Create(ctx, &domain.User{
		UUID:         domain.NewUUID(),
		Username:     username,
		Email:        profile.Email,
		DisplayName:  profile.DisplayName,
		AvatarURL:    profile.AvatarURL,
		PasswordHash: nil,
		Role:         invite.Role,
		IsApproved:   true,
		IsDisabled:   false,
		Permissions:  invite.Permissions,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return nil, err
	}

	if len(invite.LibraryIDs) > 0 {
		if err := s.userRepo.SetLibraryAccess(ctx, createdUser.ID, invite.LibraryIDs); err != nil {
			return nil, err
		}
	}

	if _, err := s.oauthRepo.Create(ctx, &domain.OAuthIdentity{
		UserID:         createdUser.ID,
		Provider:       provider,
		ProviderUserID: profile.ProviderUserID,
		Email:          profile.Email,
		DisplayName:    profile.DisplayName,
		AvatarURL:      profile.AvatarURL,
		CreatedAt:      now,
	}); err != nil {
		return nil, err
	}

	tokens, err := s.authSvc.IssueTokensForUser(ctx, createdUser, "web", "Browser", "Pequod Web", "1.0")
	if err != nil {
		return nil, err
	}

	s.logActivity(ctx, &createdUser.ID, "oauth.registered", fmt.Sprintf("User %s registered via %s with invite", createdUser.Username, provider), "info", "")
	return &OAuthCallbackResult{
		User:   createdUser,
		Tokens: tokens,
	}, nil
}

func (s *oauthService) GetUserIdentities(ctx context.Context, userID int64) ([]domain.OAuthIdentity, error) {
	return s.oauthRepo.GetByUserID(ctx, userID)
}

func (s *oauthService) UnlinkIdentity(ctx context.Context, userID int64, provider string) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	idents, err := s.oauthRepo.GetByUserID(ctx, userID)
	if err != nil {
		return err
	}

	found := false
	for _, ident := range idents {
		if ident.Provider == p {
			found = true
			break
		}
	}
	if !found {
		return domain.ErrNotFound
	}

	if len(user.PasswordHash) == 0 && len(idents) <= 1 {
		return domain.ErrInvalidInput
	}

	if err := s.oauthRepo.DeleteByUserAndProvider(ctx, userID, p); err != nil {
		return err
	}

	s.logActivity(ctx, &userID, "oauth.unlinked", fmt.Sprintf("User %s unlinked %s account", user.Username, p), "info", "")
	return nil
}

func (s *oauthService) resolveProvider(ctx context.Context, provider string) (*oauth2.Config, OAuthProviderEndpoints, error) {
	var (
		clientID     string
		clientSecret string
		redirectURL  string
		scopes       []string
		ep           OAuthProviderEndpoints
	)

	switch provider {
	case "google":
		pCfg := s.cfg.OAuth.Google
		if !pCfg.Enabled || strings.TrimSpace(pCfg.ClientID) == "" {
			return nil, ep, domain.ErrOAuthProviderDisabled
		}
		clientID = pCfg.ClientID
		clientSecret = pCfg.ClientSecret
		redirectURL = pCfg.RedirectURL
		scopes = []string{"openid", "email", "profile"}
		ep = OAuthProviderEndpoints{
			AuthURL:     endpoints.Google.AuthURL,
			TokenURL:    endpoints.Google.TokenURL,
			UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		}
	case "github":
		pCfg := s.cfg.OAuth.GitHub
		if !pCfg.Enabled || strings.TrimSpace(pCfg.ClientID) == "" {
			return nil, ep, domain.ErrOAuthProviderDisabled
		}
		clientID = pCfg.ClientID
		clientSecret = pCfg.ClientSecret
		redirectURL = pCfg.RedirectURL
		scopes = []string{"read:user", "user:email"}
		ep = OAuthProviderEndpoints{
			AuthURL:     endpoints.GitHub.AuthURL,
			TokenURL:    endpoints.GitHub.TokenURL,
			UserInfoURL: "https://api.github.com/user",
			EmailsURL:   "https://api.github.com/user/emails",
		}
	case "discord":
		pCfg := s.cfg.OAuth.Discord
		if !pCfg.Enabled || strings.TrimSpace(pCfg.ClientID) == "" {
			return nil, ep, domain.ErrOAuthProviderDisabled
		}
		clientID = pCfg.ClientID
		clientSecret = pCfg.ClientSecret
		redirectURL = pCfg.RedirectURL
		scopes = []string{"identify", "email"}
		ep = OAuthProviderEndpoints{
			AuthURL:     "https://discord.com/api/oauth2/authorize",
			TokenURL:    "https://discord.com/api/oauth2/token",
			UserInfoURL: "https://discord.com/api/users/@me",
		}
	case "oidc":
		pCfg := s.cfg.OAuth.OIDC
		if !pCfg.Enabled || strings.TrimSpace(pCfg.ClientID) == "" || strings.TrimSpace(pCfg.IssuerURL) == "" {
			return nil, ep, domain.ErrOAuthProviderDisabled
		}
		clientID = pCfg.ClientID
		clientSecret = pCfg.ClientSecret
		redirectURL = pCfg.RedirectURL
		scopes = []string{"openid", "profile", "email"}
		if ov, ok := s.overrides["oidc"]; ok {
			ep = ov
		} else {
			discovered, err := s.discoverOIDC(ctx, pCfg.IssuerURL)
			if err != nil {
				return nil, ep, err
			}
			ep = discovered
		}
	default:
		return nil, ep, domain.ErrOAuthProviderDisabled
	}

	if ov, ok := s.overrides[provider]; ok {
		if ov.AuthURL != "" {
			ep.AuthURL = ov.AuthURL
		}
		if ov.TokenURL != "" {
			ep.TokenURL = ov.TokenURL
		}
		if ov.UserInfoURL != "" {
			ep.UserInfoURL = ov.UserInfoURL
		}
		if ov.EmailsURL != "" {
			ep.EmailsURL = ov.EmailsURL
		}
	}

	finalRedirect := strings.TrimSpace(redirectURL)
	if finalRedirect == "" {
		publicURL := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
		if publicURL == "" {
			return nil, ep, domain.ErrInvalidInput
		}
		finalRedirect = publicURL + "/api/v1/auth/oauth/" + provider + "/callback"
	}

	return &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  finalRedirect,
		Scopes:       scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  ep.AuthURL,
			TokenURL: ep.TokenURL,
		},
	}, ep, nil
}

func (s *oauthService) discoverOIDC(ctx context.Context, issuerURL string) (OAuthProviderEndpoints, error) {
	base := strings.TrimRight(strings.TrimSpace(issuerURL), "/")
	s.mu.Lock()
	cached, ok := s.oidcCache[base]
	s.mu.Unlock()
	if ok {
		return cached, nil
	}

	discoveryURL := base + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return OAuthProviderEndpoints{}, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return OAuthProviderEndpoints{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return OAuthProviderEndpoints{}, fmt.Errorf("oidc discovery failed with status %d", resp.StatusCode)
	}

	var doc struct {
		AuthEndpoint     string `json:"authorization_endpoint"`
		TokenEndpoint    string `json:"token_endpoint"`
		UserInfoEndpoint string `json:"userinfo_endpoint"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return OAuthProviderEndpoints{}, err
	}
	if doc.AuthEndpoint == "" || doc.TokenEndpoint == "" || doc.UserInfoEndpoint == "" {
		return OAuthProviderEndpoints{}, fmt.Errorf("oidc discovery document missing required endpoints")
	}

	ep := OAuthProviderEndpoints{
		AuthURL:     doc.AuthEndpoint,
		TokenURL:    doc.TokenEndpoint,
		UserInfoURL: doc.UserInfoEndpoint,
	}
	s.mu.Lock()
	s.oidcCache[base] = ep
	s.mu.Unlock()
	return ep, nil
}

type oauthUserProfile struct {
	ProviderUserID    string
	PreferredUsername string
	Email             string
	DisplayName       string
	AvatarURL         string
}

func (s *oauthService) fetchUserProfile(ctx context.Context, provider string, ep OAuthProviderEndpoints, accessToken string) (*oauthUserProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.UserInfoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Pequod/1.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("userinfo endpoint returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	switch provider {
	case "google":
		var g struct {
			Sub     string `json:"sub"`
			ID      string `json:"id"`
			Email   string `json:"email"`
			Name    string `json:"name"`
			Picture string `json:"picture"`
		}
		if err := json.Unmarshal(body, &g); err != nil {
			return nil, err
		}
		uid := g.Sub
		if uid == "" {
			uid = g.ID
		}
		return &oauthUserProfile{
			ProviderUserID: uid,
			Email:          strings.TrimSpace(g.Email),
			DisplayName:    strings.TrimSpace(g.Name),
			AvatarURL:      strings.TrimSpace(g.Picture),
		}, nil

	case "github":
		var gh struct {
			ID        json.Number `json:"id"`
			Login     string      `json:"login"`
			Name      string      `json:"name"`
			Email     string      `json:"email"`
			AvatarURL string      `json:"avatar_url"`
		}
		if err := json.Unmarshal(body, &gh); err != nil {
			return nil, err
		}
		email := strings.TrimSpace(gh.Email)
		if email == "" && ep.EmailsURL != "" {
			email = s.fetchGitHubPrimaryEmail(ctx, ep.EmailsURL, accessToken)
		}
		displayName := strings.TrimSpace(gh.Name)
		if displayName == "" {
			displayName = gh.Login
		}
		return &oauthUserProfile{
			ProviderUserID:    gh.ID.String(),
			PreferredUsername: gh.Login,
			Email:             email,
			DisplayName:       displayName,
			AvatarURL:         strings.TrimSpace(gh.AvatarURL),
		}, nil

	case "discord":
		var d struct {
			ID         string `json:"id"`
			Username   string `json:"username"`
			GlobalName string `json:"global_name"`
			Email      string `json:"email"`
			Avatar     string `json:"avatar"`
		}
		if err := json.Unmarshal(body, &d); err != nil {
			return nil, err
		}
		displayName := strings.TrimSpace(d.GlobalName)
		if displayName == "" {
			displayName = d.Username
		}
		avatarURL := ""
		if d.Avatar != "" && d.ID != "" {
			if strings.HasPrefix(d.Avatar, "http://") || strings.HasPrefix(d.Avatar, "https://") {
				avatarURL = d.Avatar
			} else {
				avatarURL = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", d.ID, d.Avatar)
			}
		}
		return &oauthUserProfile{
			ProviderUserID:    d.ID,
			PreferredUsername: d.Username,
			Email:             strings.TrimSpace(d.Email),
			DisplayName:       displayName,
			AvatarURL:         avatarURL,
		}, nil

	case "oidc":
		var o struct {
			Sub               string `json:"sub"`
			PreferredUsername string `json:"preferred_username"`
			Name              string `json:"name"`
			Email             string `json:"email"`
			Picture           string `json:"picture"`
		}
		if err := json.Unmarshal(body, &o); err != nil {
			return nil, err
		}
		return &oauthUserProfile{
			ProviderUserID:    o.Sub,
			PreferredUsername: o.PreferredUsername,
			Email:             strings.TrimSpace(o.Email),
			DisplayName:       strings.TrimSpace(o.Name),
			AvatarURL:         strings.TrimSpace(o.Picture),
		}, nil
	}

	return nil, domain.ErrOAuthProviderDisabled
}

func (s *oauthService) fetchGitHubPrimaryEmail(ctx context.Context, emailsURL, accessToken string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, emailsURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Pequod/1.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}

	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&emails); err != nil {
		return ""
	}
	for _, e := range emails {
		if e.Primary && e.Verified && e.Email != "" {
			return strings.TrimSpace(e.Email)
		}
	}
	for _, e := range emails {
		if e.Verified && e.Email != "" {
			return strings.TrimSpace(e.Email)
		}
	}
	return ""
}

var nonUsernameCharRegex = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func (s *oauthService) generateUniqueUsername(ctx context.Context, profile *oauthUserProfile, provider string) string {
	candidate := profile.PreferredUsername
	if candidate == "" && profile.Email != "" {
		if parts := strings.SplitN(profile.Email, "@", 2); len(parts) > 0 {
			candidate = parts[0]
		}
	}
	if candidate == "" {
		candidate = profile.DisplayName
	}

	candidate = nonUsernameCharRegex.ReplaceAllString(strings.TrimSpace(candidate), "_")
	candidate = strings.Trim(candidate, "._-")
	if len(candidate) < 3 {
		shortID := profile.ProviderUserID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		shortID = nonUsernameCharRegex.ReplaceAllString(shortID, "")
		candidate = fmt.Sprintf("%s_%s", provider, shortID)
		if len(candidate) < 3 {
			candidate = provider + "_user"
		}
	}
	if len(candidate) > 56 {
		candidate = candidate[:56]
	}

	if _, err := s.userRepo.GetByUsername(ctx, candidate); errors.Is(err, domain.ErrNotFound) {
		return candidate
	}
	for i := 1; i <= 100; i++ {
		next := fmt.Sprintf("%s_%d", candidate, i)
		if _, err := s.userRepo.GetByUsername(ctx, next); errors.Is(err, domain.ErrNotFound) {
			return next
		}
	}
	suffix, _ := randomHex(4)
	return fmt.Sprintf("%s_%s", candidate, suffix)
}

func (s *oauthService) logActivity(ctx context.Context, userID *int64, eventType, message, severity, metadata string) {
	if s.activitySvc != nil {
		s.activitySvc.Log(ctx, userID, eventType, nil, message, severity, metadata)
	}
}
