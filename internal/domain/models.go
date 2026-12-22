package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// NewUUID returns a new 32-character lowercase hex UUID without dashes.
func NewUUID() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")
}

// NormalizeUUID normalizes a UUID string to 32-character lowercase hex without dashes.
func NormalizeUUID(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
}

// FormatDashedUUID formats a 32-character hex UUID into 8-4-4-4-12 dashed format.
func FormatDashedUUID(s string) string {
	n := NormalizeUUID(s)
	if len(n) != 32 {
		return s
	}
	if parsed, err := uuid.Parse(n); err == nil {
		return parsed.String()
	}
	return fmt.Sprintf("%s-%s-%s-%s-%s", n[0:8], n[8:12], n[12:16], n[16:20], n[20:32])
}

const (
	RoleAdmin = 0
	RoleUser  = 1

	SessionTypePequod   = "pequod"
	SessionTypeJellyfin = "jellyfin"

	LibraryTypeMovies = "movies"
	LibraryTypeSeries = "series"

	MediaTypeMovie   = "movie"
	MediaTypeSeries  = "series"
	MediaTypeSeason  = "season"
	MediaTypeEpisode = "episode"

	StreamTypeVideo    = "video"
	StreamTypeAudio    = "audio"
	StreamTypeSubtitle = "subtitle"

	ArtworkTypePrimary  = "primary"
	ArtworkTypeBackdrop = "backdrop"
	ArtworkTypeThumb    = "thumb"
	ArtworkTypeLogo     = "logo"
	ArtworkTypeBanner   = "banner"

	RegistrationModeInviteOnly       = "invite_only"
	RegistrationModeApprovalRequired = "approval_required"
)

type UserPermissions struct {
	AllowDirectPlay  bool  `json:"allow_direct_play"`
	AllowTranscoding bool  `json:"allow_transcoding"`
	AllowDownload    bool  `json:"allow_download"`
	MaxBitrate       int64 `json:"max_bitrate"` // bps; 0 = unlimited
	AllLibraries     bool  `json:"all_libraries"`
}

func DefaultUserPermissions() UserPermissions {
	return UserPermissions{
		AllowDirectPlay:  true,
		AllowTranscoding: true,
		AllowDownload:    true,
		MaxBitrate:       0,
		AllLibraries:     true,
	}
}

type User struct {
	ID            int64           `json:"id"`
	UUID          string          `json:"uuid"`
	Username      string          `json:"username"`
	Email         string          `json:"email,omitempty"`
	DisplayName   string          `json:"display_name,omitempty"`
	PasswordHash  []byte          `json:"-"`
	Role          int             `json:"role"` // 0 = RoleAdmin, 1 = RoleUser
	IsApproved    bool            `json:"is_approved"`
	IsDisabled    bool            `json:"is_disabled"`
	AvatarURL     string          `json:"avatar_url,omitempty"`
	Permissions   UserPermissions `json:"permissions"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	LastLoginAt   *time.Time      `json:"last_login_at,omitempty"`
	SessionID     string          `json:"-"`
	AppPasswordID *int64          `json:"-"`
}

func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleAdmin }

type OAuthIdentity struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	Provider       string    `json:"provider"`
	ProviderUserID string    `json:"provider_user_id"`
	Email          string    `json:"email,omitempty"`
	DisplayName    string    `json:"display_name,omitempty"`
	AvatarURL      string    `json:"avatar_url,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Invite struct {
	ID          int64           `json:"id"`
	Token       string          `json:"token"`
	Email       string          `json:"email,omitempty"`
	CreatedBy   int64           `json:"created_by"`
	Role        int             `json:"role"`
	Permissions UserPermissions `json:"permissions"`
	LibraryIDs  []int64         `json:"library_ids"`
	MaxUses     int             `json:"max_uses"`
	UseCount    int             `json:"use_count"`
	ExpiresAt   *time.Time      `json:"expires_at,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

type JellyfinAppPassword struct {
	ID           int64      `json:"id"`
	UUID         string     `json:"uuid"`
	UserID       int64      `json:"user_id"`
	Name         string     `json:"name"`
	PasswordHash []byte     `json:"-"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
}

type JellyfinAppPasswordCreated struct {
	AppPassword       JellyfinAppPassword `json:"app_password"`
	PlaintextPassword string              `json:"password"`
}

type Session struct {
	ID               string    `json:"id"`
	UserID           int64     `json:"user_id"`
	SessionType      string    `json:"session_type"` // "pequod" | "jellyfin"
	AppPasswordID    *int64    `json:"app_password_id,omitempty"`
	TokenHash        string    `json:"-"`
	AccessToken      string    `json:"-"`
	RefreshToken     string    `json:"-"`
	DeviceID         string    `json:"device_id"`
	DeviceName       string    `json:"device_name"`
	ClientName       string    `json:"client_name"`
	ClientVersion    string    `json:"client_version"`
	RemoteAddr       string    `json:"remote_addr,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	LastActivityAt   time.Time `json:"last_activity_at"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type MediaLibrary struct {
	ID            int64      `json:"id"`
	UUID          string     `json:"uuid"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	DevicePath    string     `json:"path"`
	MediaType     string     `json:"media_type"` // "movies" | "series"
	OwnerID       int64      `json:"owner_id"`
	ScanEnabled   bool       `json:"scan_enabled"`
	LastScannedAt *time.Time `json:"last_scanned_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type Person struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
	Type string `json:"type"` // "Actor" | "Director" | "Writer"
}

type MediaItem struct {
	ID              int64           `json:"id"`
	UUID            string          `json:"uuid"`
	LibraryID       int64           `json:"library_id"`
	ParentID        *int64          `json:"parent_id,omitempty"`
	SeriesID        *int64          `json:"series_id,omitempty"`
	MediaType       string          `json:"media_type"` // "movie" | "series" | "season" | "episode"
	Title           string          `json:"title"`
	OriginalTitle   string          `json:"original_title,omitempty"`
	SortTitle       string          `json:"sort_title"`
	Overview        string          `json:"overview,omitempty"`
	Tagline         string          `json:"tagline,omitempty"`
	Year            int             `json:"year,omitempty"`
	PremiereDate    string          `json:"premiere_date,omitempty"`
	OfficialRating  string          `json:"official_rating,omitempty"`
	CommunityRating float64         `json:"community_rating,omitempty"`
	RuntimeTicks    int64           `json:"runtime_ticks,omitempty"`
	SeasonNumber    int             `json:"season_number,omitempty"`
	EpisodeNumber   int             `json:"episode_number,omitempty"`
	FilePath        string          `json:"file_path,omitempty"`
	FileSize        int64           `json:"file_size,omitempty"`
	Container       string          `json:"container,omitempty"`
	VideoCodec      string          `json:"video_codec,omitempty"`
	AudioCodec      string          `json:"audio_codec,omitempty"`
	Width           int             `json:"width,omitempty"`
	Height          int             `json:"height,omitempty"`
	Bitrate         int64           `json:"bitrate,omitempty"`
	Genres          []string        `json:"genres,omitempty"`
	Studios         []string        `json:"studios,omitempty"`
	People          []Person        `json:"people,omitempty"`
	TMDBID          *int64          `json:"tmdb_id,omitempty"`
	IMDBID          string          `json:"imdb_id,omitempty"`
	TVDBID          *int64          `json:"tvdb_id,omitempty"`
	AddedAt         time.Time       `json:"added_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	Streams         []MediaStream   `json:"streams,omitempty"`
	Artwork         []Artwork       `json:"artwork,omitempty"`
	UserState       *UserMediaState `json:"user_state,omitempty"`
	SeriesName      string          `json:"series_name,omitempty"`
	SeriesUUID      string          `json:"series_uuid,omitempty"`
	SeasonUUID      string          `json:"season_uuid,omitempty"`
}

type MediaStream struct {
	ID           int64  `json:"id"`
	ItemID       int64  `json:"item_id"`
	StreamIndex  int    `json:"stream_index"`
	StreamType   string `json:"stream_type"` // "video" | "audio" | "subtitle"
	Codec        string `json:"codec"`
	Profile      string `json:"profile,omitempty"`
	Language     string `json:"language,omitempty"`
	Title        string `json:"title,omitempty"`
	IsDefault    bool   `json:"is_default"`
	IsForced     bool   `json:"is_forced"`
	IsExternal   bool   `json:"is_external"`
	ExternalPath string `json:"external_path,omitempty"`
	Channels     int    `json:"channels,omitempty"`
	SampleRate   int    `json:"sample_rate,omitempty"`
	Bitrate      int64  `json:"bitrate,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	PixelFormat  string `json:"pixel_format,omitempty"`
}

type Artwork struct {
	ID          int64  `json:"id"`
	ItemID      int64  `json:"item_id"`
	ArtworkType string `json:"artwork_type"` // "primary" | "backdrop" | "thumb" | "logo" | "banner"
	SourceURL   string `json:"source_url,omitempty"`
	LocalPath   string `json:"local_path,omitempty"`
	Blurhash    string `json:"blurhash,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Tag         string `json:"tag"`
}

type UserMediaState struct {
	UserID        int64      `json:"user_id"`
	ItemID        int64      `json:"item_id"`
	PositionTicks int64      `json:"position_ticks"`
	Played        bool       `json:"played"`
	PlayCount     int        `json:"play_count"`
	IsFavorite    bool       `json:"is_favorite"`
	LastPlayedAt  *time.Time `json:"last_played_at,omitempty"`
}

type Collection struct {
	ID        int64     `json:"id"`
	UUID      string    `json:"uuid"`
	Name      string    `json:"name"`
	Overview  string    `json:"overview,omitempty"`
	CreatedBy int64     `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type Playlist struct {
	ID        int64     `json:"id"`
	UUID      string    `json:"uuid"`
	Name      string    `json:"name"`
	OwnerID   int64     `json:"owner_id"`
	MediaType string    `json:"media_type"`
	CreatedAt time.Time `json:"created_at"`
}

type ActivityLog struct {
	ID        int64     `json:"id"`
	UserID    *int64    `json:"user_id,omitempty"`
	Username  string    `json:"username,omitempty"`
	EventType string    `json:"event_type"`
	ItemID    *int64    `json:"item_id,omitempty"`
	Message   string    `json:"message"`
	Severity  string    `json:"severity"` // "info" | "warn" | "error"
	Metadata  string    `json:"metadata,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type PlaybackHistory struct {
	ID              int64      `json:"id"`
	UserID          int64      `json:"user_id"`
	Username        string     `json:"username,omitempty"`
	ItemID          int64      `json:"item_id"`
	ItemTitle       string     `json:"item_title,omitempty"`
	MediaType       string     `json:"media_type,omitempty"`
	ClientName      string     `json:"client_name"`
	DeviceName      string     `json:"device_name"`
	PlayMethod      string     `json:"play_method"`
	StartedAt       time.Time  `json:"started_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	DurationSeconds int64      `json:"duration_seconds"`
}

type TopPlayedItem struct {
	ItemID       int64  `json:"item_id"`
	UUID         string `json:"uuid"`
	Title        string `json:"title"`
	MediaType    string `json:"media_type"`
	PlayCount    int64  `json:"play_count"`
	TotalSeconds int64  `json:"total_seconds"`
}

type UserPlayStat struct {
	UserID       int64  `json:"user_id"`
	Username     string `json:"username"`
	PlayCount    int64  `json:"play_count"`
	TotalSeconds int64  `json:"total_seconds"`
}

type PlaybackStats struct {
	TotalPlays        int64           `json:"total_plays"`
	TotalWatchSeconds int64           `json:"total_watch_seconds"`
	ActiveUsers       int64           `json:"active_users"`
	TopItems          []TopPlayedItem `json:"top_items"`
	PlaysByUser       []UserPlayStat  `json:"plays_by_user"`
}

type DisplayPreference struct {
	ID        string    `json:"id"`
	UserID    int64     `json:"user_id"`
	Client    string    `json:"client"`
	Data      string    `json:"data"`
	UpdatedAt time.Time `json:"updated_at"`
}

type OAuthProviderInfo struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

type ServerInformation struct {
	ServerID         string              `json:"server_id"`
	ServerName       string              `json:"server_name"`
	Hostname         string              `json:"hostname"`
	ServerVersion    string              `json:"server_version"`
	OperatingSystem  string              `json:"operating_system"`
	FinishedWizard   bool                `json:"finished_wizard"`
	JellyfinBasePath string              `json:"jellyfin_base_path"`
	RegistrationMode string              `json:"registration_mode"`
	OAuthProviders   []OAuthProviderInfo `json:"oauth_providers,omitempty"`
}

type FolderItem struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type PlaybackInfoResponse struct {
	SessionID       string        `json:"session_id,omitempty"`
	MediaID         string        `json:"media_id"`
	MediaUUID       string        `json:"media_uuid"`
	PlayMethod      string        `json:"play_method"` // "DirectPlay" | "Remux" | "Transcode"
	Preset          string        `json:"preset,omitempty"`
	StreamURL       string        `json:"stream_url"`
	DirectStreamURL string        `json:"direct_stream_url,omitempty"`
	UserID          string        `json:"user_id"`
	Container       string        `json:"container,omitempty"`
	RuntimeTicks    int64         `json:"runtime_ticks,omitempty"`
	Streams         []MediaStream `json:"streams,omitempty"`
}

type StreamingSessionInfo struct {
	SessionID    string    `json:"session_id"`
	MediaID      string    `json:"media_id"`
	MediaUUID    string    `json:"media_uuid,omitempty"`
	MediaTitle   string    `json:"media_title,omitempty"`
	UserID       int64     `json:"user_id"`
	Username     string    `json:"username,omitempty"`
	PlayMethod   string    `json:"play_method"`
	DeviceID     string    `json:"device_id,omitempty"`
	ClientName   string    `json:"client_name,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	LastAccessAt time.Time `json:"last_access_at"`
}
