package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/services"
)

const (
	JellyfinUserContextKey     = "jellyfin_user"
	JellyfinSessionContextKey  = "jellyfin_session"
	JellyfinTokenContextKey    = "jellyfin_token"
	JellyfinAuthMetaContextKey = "jellyfin_auth_meta"
)

// MediaBrowserAuth holds parsed fields from a Jellyfin/Emby Authorization header.
type MediaBrowserAuth struct {
	Scheme   string
	Client   string
	Device   string
	DeviceID string
	Version  string
	Token    string
}

// ParseMediaBrowserHeader parses a MediaBrowser / Emby authorization header value.
// It strips an optional "MediaBrowser " or "Emby " prefix (case-insensitive) and
// parses comma-separated key=value pairs (quoted or unquoted) case-insensitively.
func ParseMediaBrowserHeader(headerVal string) MediaBrowserAuth {
	var auth MediaBrowserAuth
	s := strings.TrimSpace(headerVal)
	if s == "" {
		return auth
	}

	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "mediabrowser "):
		auth.Scheme = "MediaBrowser"
		s = strings.TrimSpace(s[len("mediabrowser "):])
	case lower == "mediabrowser":
		auth.Scheme = "MediaBrowser"
		return auth
	case strings.HasPrefix(lower, "emby "):
		auth.Scheme = "Emby"
		s = strings.TrimSpace(s[len("emby "):])
	case lower == "emby":
		auth.Scheme = "Emby"
		return auth
	}

	pairs := splitAuthPairs(s)
	for _, pair := range pairs {
		eqIdx := strings.IndexByte(pair, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(pair[:eqIdx]))
		val := strings.TrimSpace(pair[eqIdx+1:])
		val = unquoteAuthValue(val)

		switch key {
		case "client":
			auth.Client = val
		case "device":
			auth.Device = val
		case "deviceid":
			auth.DeviceID = val
		case "version":
			auth.Version = val
		case "token":
			auth.Token = val
		}
	}

	return auth
}

func splitAuthPairs(s string) []string {
	var pairs []string
	var cur strings.Builder
	inQuotes := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuotes {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			cur.WriteByte(ch)
			continue
		}
		if ch == ',' && !inQuotes {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				pairs = append(pairs, part)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if part := strings.TrimSpace(cur.String()); part != "" {
		pairs = append(pairs, part)
	}
	return pairs
}

func unquoteAuthValue(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		inner := v[1 : len(v)-1]
		inner = strings.ReplaceAll(inner, `\"`, `"`)
		inner = strings.ReplaceAll(inner, `\\`, `\`)
		return inner
	}
	return v
}

// ExtractJellyfinAuth extracts the Jellyfin token and client/device metadata from
// Authorization, X-Emby-Authorization, X-Emby-Token, X-MediaBrowser-Token, or ?api_key= / ?ApiKey=.
func ExtractJellyfinAuth(c echo.Context) (string, MediaBrowserAuth) {
	var meta MediaBrowserAuth
	if c == nil || c.Request() == nil {
		return "", meta
	}

	h := c.Request().Header
	if authHeader := strings.TrimSpace(h.Get("Authorization")); authHeader != "" {
		low := strings.ToLower(authHeader)
		if strings.HasPrefix(low, "mediabrowser") || strings.HasPrefix(low, "emby") {
			meta = ParseMediaBrowserHeader(authHeader)
		}
	}

	if xEmbyAuth := strings.TrimSpace(h.Get("X-Emby-Authorization")); xEmbyAuth != "" {
		parsed := ParseMediaBrowserHeader(xEmbyAuth)
		mergeMediaBrowserAuth(&meta, parsed)
	}

	token := meta.Token
	if token == "" {
		token = strings.TrimSpace(h.Get("X-Emby-Token"))
	}
	if token == "" {
		token = strings.TrimSpace(h.Get("X-MediaBrowser-Token"))
	}
	if token == "" {
		token = strings.TrimSpace(c.QueryParam("api_key"))
	}
	if token == "" {
		token = strings.TrimSpace(c.QueryParam("ApiKey"))
	}
	if token == "" {
		for k, vals := range c.QueryParams() {
			if (strings.EqualFold(k, "api_key") || strings.EqualFold(k, "apikey")) && len(vals) > 0 {
				if v := strings.TrimSpace(vals[0]); v != "" {
					token = v
					break
				}
			}
		}
	}

	if meta.Token == "" && token != "" {
		meta.Token = token
	}
	return token, meta
}

func mergeMediaBrowserAuth(dst *MediaBrowserAuth, src MediaBrowserAuth) {
	if dst.Scheme == "" {
		dst.Scheme = src.Scheme
	}
	if dst.Client == "" {
		dst.Client = src.Client
	}
	if dst.Device == "" {
		dst.Device = src.Device
	}
	if dst.DeviceID == "" {
		dst.DeviceID = src.DeviceID
	}
	if dst.Version == "" {
		dst.Version = src.Version
	}
	if dst.Token == "" {
		dst.Token = src.Token
	}
}

type JellyfinMiddleware struct {
	authService services.AuthService
}

func NewJellyfinMiddleware(authService services.AuthService) *JellyfinMiddleware {
	return &JellyfinMiddleware{
		authService: authService,
	}
}

func JellyfinUser(c echo.Context) *domain.User {
	if c == nil {
		return nil
	}
	u, ok := c.Get(JellyfinUserContextKey).(*domain.User)
	if !ok {
		return nil
	}
	return u
}

func JellyfinSession(c echo.Context) *domain.Session {
	if c == nil {
		return nil
	}
	s, ok := c.Get(JellyfinSessionContextKey).(*domain.Session)
	if !ok {
		return nil
	}
	return s
}

func JellyfinToken(c echo.Context) string {
	if c == nil {
		return ""
	}
	t, ok := c.Get(JellyfinTokenContextKey).(string)
	if !ok {
		return ""
	}
	return t
}

func JellyfinAuthMeta(c echo.Context) MediaBrowserAuth {
	if c == nil {
		return MediaBrowserAuth{}
	}
	m, ok := c.Get(JellyfinAuthMetaContextKey).(MediaBrowserAuth)
	if !ok {
		return MediaBrowserAuth{}
	}
	return m
}

func (m *JellyfinMiddleware) RequireAuth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		token, meta := ExtractJellyfinAuth(c)
		if token == "" {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Jellyfin authentication token required",
			})
		}
		if m.authService == nil {
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Authentication service unavailable",
			})
		}

		user, session, err := m.authService.ValidateJellyfinToken(c.Request().Context(), token)
		if err != nil {
			if errors.Is(err, domain.ErrAccountDisabled) || errors.Is(err, domain.ErrAccountPendingApproval) {
				return c.JSON(http.StatusForbidden, map[string]string{
					"message": err.Error(),
				})
			}
			return c.JSON(http.StatusUnauthorized, map[string]string{
				"message": "Invalid or revoked Jellyfin token",
				"error":   err.Error(),
			})
		}

		c.Set(JellyfinUserContextKey, user)
		c.Set(JellyfinSessionContextKey, session)
		c.Set(JellyfinTokenContextKey, token)
		c.Set(JellyfinAuthMetaContextKey, meta)
		return next(c)
	}
}

func (m *JellyfinMiddleware) RequireAdmin(next echo.HandlerFunc) echo.HandlerFunc {
	return m.RequireAuth(func(c echo.Context) error {
		user := JellyfinUser(c)
		if user == nil || user.Role != domain.RoleAdmin {
			return c.JSON(http.StatusForbidden, map[string]string{
				"message": "Administrator privileges required",
			})
		}
		return next(c)
	})
}
