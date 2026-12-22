package jellyfin

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/pkg/transcoder"
)

const jellyfinProtocolVersion = "10.10.3"

type PublicSystemInfo struct {
	LocalAddress           string `json:"LocalAddress,omitempty"`
	ServerName             string `json:"ServerName"`
	Version                string `json:"Version"`
	ProductName            string `json:"ProductName"`
	OperatingSystem        string `json:"OperatingSystem,omitempty"`
	Id                     string `json:"Id"`
	StartupWizardCompleted bool   `json:"StartupWizardCompleted"`
}

type SystemInfo struct {
	LocalAddress           string `json:"LocalAddress,omitempty"`
	ServerName             string `json:"ServerName"`
	Version                string `json:"Version"`
	ProductName            string `json:"ProductName"`
	OperatingSystem        string `json:"OperatingSystem"`
	Id                     string `json:"Id"`
	StartupWizardCompleted bool   `json:"StartupWizardCompleted"`
	HasUpdateAvailable     bool   `json:"HasUpdateAvailable"`
	CanSelfRestart         bool   `json:"CanSelfRestart"`
	CanLaunchWebBrowser    bool   `json:"CanLaunchWebBrowser"`
	SupportsLibraryMonitor bool   `json:"SupportsLibraryMonitor"`
	WebSocketPortNumber    int    `json:"WebSocketPortNumber"`
	TranscodingTempPath    string `json:"TranscodingTempPath,omitempty"`
	CachePath              string `json:"CachePath,omitempty"`
	LogPath                string `json:"LogPath,omitempty"`
	EncoderLocation        string `json:"EncoderLocation,omitempty"`
	SystemArchitecture     string `json:"SystemArchitecture,omitempty"`
}

type UserConfiguration struct {
	PlayDefaultAudioTrack      bool     `json:"PlayDefaultAudioTrack"`
	SubtitleLanguagePreference string   `json:"SubtitleLanguagePreference"`
	DisplayMissingEpisodes     bool     `json:"DisplayMissingEpisodes"`
	SubtitleMode               string   `json:"SubtitleMode"`
	EnableLocalPassword        bool     `json:"EnableLocalPassword"`
	OrderedViews               []string `json:"OrderedViews"`
	LatestItemsExcludes        []string `json:"LatestItemsExcludes"`
	MyMediaExcludes            []string `json:"MyMediaExcludes"`
	HidePlayedInLatest         bool     `json:"HidePlayedInLatest"`
	RememberAudioSelections    bool     `json:"RememberAudioSelections"`
	RememberSubtitleSelections bool     `json:"RememberSubtitleSelections"`
	EnableNextEpisodeAutoPlay  bool     `json:"EnableNextEpisodeAutoPlay"`
}

type UserPolicy struct {
	IsAdministrator                  bool     `json:"IsAdministrator"`
	IsHidden                         bool     `json:"IsHidden"`
	IsDisabled                       bool     `json:"IsDisabled"`
	EnableAllFolders                 bool     `json:"EnableAllFolders"`
	EnabledFolders                   []string `json:"EnabledFolders"`
	EnableMediaPlayback              bool     `json:"EnableMediaPlayback"`
	EnableAudioPlaybackTranscoding   bool     `json:"EnableAudioPlaybackTranscoding"`
	EnableVideoPlaybackTranscoding   bool     `json:"EnableVideoPlaybackTranscoding"`
	EnablePlaybackRemuxing           bool     `json:"EnablePlaybackRemuxing"`
	EnableContentDownloading         bool     `json:"EnableContentDownloading"`
	EnableLiveTvAccess               bool     `json:"EnableLiveTvAccess"`
	EnableSyncTranscoding            bool     `json:"EnableSyncTranscoding"`
	EnableMediaConversion            bool     `json:"EnableMediaConversion"`
	EnablePublicSharing              bool     `json:"EnablePublicSharing"`
	RemoteClientBitrateLimit         int64    `json:"RemoteClientBitrateLimit"`
	AuthenticationProviderId         string   `json:"AuthenticationProviderId"`
	PasswordResetProviderId          string   `json:"PasswordResetProviderId"`
	SyncPlayAccess                   string   `json:"SyncPlayAccess"`
	InvalidLoginAttemptCount         int      `json:"InvalidLoginAttemptCount"`
	LoginAttemptsBeforeLockout       int      `json:"LoginAttemptsBeforeLockout"`
	MaxActiveSessions                int      `json:"MaxActiveSessions"`
	EnableRemoteControlOfOtherUsers  bool     `json:"EnableRemoteControlOfOtherUsers"`
	EnableSharedDeviceControl        bool     `json:"EnableSharedDeviceControl"`
	EnableRemoteAccess               bool     `json:"EnableRemoteAccess"`
	EnableCollectionManagement       bool     `json:"EnableCollectionManagement"`
	EnableSubtitleManagement         bool     `json:"EnableSubtitleManagement"`
	ForceRemoteSourceTranscoding     bool     `json:"ForceRemoteSourceTranscoding"`
}

type UserDto struct {
	Name                      string            `json:"Name"`
	ServerId                  string            `json:"ServerId"`
	Id                        string            `json:"Id"`
	HasPassword               bool              `json:"HasPassword"`
	HasConfiguredPassword     bool              `json:"HasConfiguredPassword"`
	HasConfiguredEasyPassword bool              `json:"HasConfiguredEasyPassword"`
	EnableAutoLogin           bool              `json:"EnableAutoLogin"`
	LastLoginDate             *string           `json:"LastLoginDate,omitempty"`
	LastActivityDate          *string           `json:"LastActivityDate,omitempty"`
	Configuration             UserConfiguration `json:"Configuration"`
	Policy                    UserPolicy        `json:"Policy"`
}

type PlayerStateInfo struct {
	PositionTicks       int64  `json:"PositionTicks"`
	CanSeek             bool   `json:"CanSeek"`
	IsPaused            bool   `json:"IsPaused"`
	IsMuted             bool   `json:"IsMuted"`
	VolumeLevel         int    `json:"VolumeLevel"`
	AudioStreamIndex    *int   `json:"AudioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"SubtitleStreamIndex,omitempty"`
	MediaSourceId       string `json:"MediaSourceId,omitempty"`
	PlayMethod          string `json:"PlayMethod,omitempty"`
	RepeatMode          string `json:"RepeatMode"`
}

type SessionCapabilitiesDto struct {
	PlayableMediaTypes           []string `json:"PlayableMediaTypes"`
	SupportedCommands            []string `json:"SupportedCommands"`
	SupportsMediaControl         bool     `json:"SupportsMediaControl"`
	SupportsPersistentIdentifier bool     `json:"SupportsPersistentIdentifier"`
}

type SessionInfoDto struct {
	PlayState          PlayerStateInfo        `json:"PlayState"`
	AdditionalUsers    []any                  `json:"AdditionalUsers"`
	Capabilities       SessionCapabilitiesDto `json:"Capabilities"`
	RemoteEndPoint     string                 `json:"RemoteEndPoint,omitempty"`
	PlayableMediaTypes []string               `json:"PlayableMediaTypes"`
	Id                 string                 `json:"Id"`
	UserId             string                 `json:"UserId"`
	UserName           string                 `json:"UserName"`
	Client             string                 `json:"Client"`
	LastActivityDate   string                 `json:"LastActivityDate"`
	DeviceName         string                 `json:"DeviceName"`
	DeviceId           string                 `json:"DeviceId"`
	ApplicationVersion string                 `json:"ApplicationVersion"`
	IsActive           bool                   `json:"IsActive"`
	SupportsMediaControl bool                 `json:"SupportsMediaControl"`
	SupportsRemoteControl bool                `json:"SupportsRemoteControl"`
	HasCustomDeviceName bool                  `json:"HasCustomDeviceName"`
	ServerId           string                 `json:"ServerId"`
	SupportedCommands  []string               `json:"SupportedCommands"`
}

type AuthenticationResult struct {
	User        UserDto        `json:"User"`
	SessionInfo SessionInfoDto `json:"SessionInfo"`
	AccessToken string         `json:"AccessToken"`
	ServerId    string         `json:"ServerId"`
}

type UserItemDataDto struct {
	PlaybackPositionTicks int64   `json:"PlaybackPositionTicks"`
	PlayCount             int     `json:"PlayCount"`
	IsFavorite            bool    `json:"IsFavorite"`
	Played                bool    `json:"Played"`
	LastPlayedDate        *string `json:"LastPlayedDate,omitempty"`
	Key                   string  `json:"Key"`
	ItemId                string  `json:"ItemId"`
}

type NameGuidPair struct {
	Name string `json:"Name"`
	Id   string `json:"Id"`
}

type BaseItemPerson struct {
	Name            string `json:"Name"`
	Id              string `json:"Id"`
	Role            string `json:"Role,omitempty"`
	Type            string `json:"Type"`
	PrimaryImageTag string `json:"PrimaryImageTag,omitempty"`
}

type MediaStream struct {
	Codec          string `json:"Codec"`
	Language       string `json:"Language,omitempty"`
	Title          string `json:"Title,omitempty"`
	DisplayTitle   string `json:"DisplayTitle,omitempty"`
	TimeBase       string `json:"TimeBase,omitempty"`
	VideoRange     string `json:"VideoRange,omitempty"`
	VideoRangeType string `json:"VideoRangeType,omitempty"`
	IsInterlaced   bool   `json:"IsInterlaced"`
	IsDefault      bool   `json:"IsDefault"`
	IsForced       bool   `json:"IsForced"`
	IsExternal     bool   `json:"IsExternal"`
	Type           string `json:"Type"`
	Index          int    `json:"Index"`
	Height         int    `json:"Height,omitempty"`
	Width          int    `json:"Width,omitempty"`
	BitRate        int64  `json:"BitRate,omitempty"`
	Channels       int    `json:"Channels,omitempty"`
	SampleRate     int    `json:"SampleRate,omitempty"`
	PixelFormat    string `json:"PixelFormat,omitempty"`
	Profile        string `json:"Profile,omitempty"`
	DeliveryMethod string `json:"DeliveryMethod,omitempty"`
	DeliveryUrl    string `json:"DeliveryUrl,omitempty"`
	IsExternalUrl  bool   `json:"IsExternalUrl,omitempty"`
	SupportsExternalStream bool `json:"SupportsExternalStream,omitempty"`
}

type MediaSourceInfo struct {
	Protocol                   string        `json:"Protocol"`
	Id                         string        `json:"Id"`
	Path                       string        `json:"Path,omitempty"`
	Type                       string        `json:"Type"`
	Container                  string        `json:"Container,omitempty"`
	Size                       int64         `json:"Size,omitempty"`
	Name                       string        `json:"Name,omitempty"`
	IsRemote                   bool          `json:"IsRemote"`
	RunTimeTicks               int64         `json:"RunTimeTicks,omitempty"`
	Bitrate                    int64         `json:"Bitrate,omitempty"`
	SupportsTranscoding        bool          `json:"SupportsTranscoding"`
	SupportsDirectStream       bool          `json:"SupportsDirectStream"`
	SupportsDirectPlay         bool          `json:"SupportsDirectPlay"`
	IsInfiniteStream           bool          `json:"IsInfiniteStream"`
	RequiresOpening            bool          `json:"RequiresOpening"`
	RequiresClosing            bool          `json:"RequiresClosing"`
	RequiresLooping            bool          `json:"RequiresLooping"`
	SupportsProbing            bool          `json:"SupportsProbing"`
	TranscodingUrl             string        `json:"TranscodingUrl,omitempty"`
	TranscodingSubProtocol     string        `json:"TranscodingSubProtocol,omitempty"`
	TranscodingContainer       string        `json:"TranscodingContainer,omitempty"`
	DirectStreamUrl            string        `json:"DirectStreamUrl,omitempty"`
	MediaStreams               []MediaStream `json:"MediaStreams"`
	MediaAttachments           []any         `json:"MediaAttachments"`
	DefaultAudioStreamIndex    *int          `json:"DefaultAudioStreamIndex,omitempty"`
	DefaultSubtitleStreamIndex *int          `json:"DefaultSubtitleStreamIndex,omitempty"`
	VideoType                  string        `json:"VideoType,omitempty"`
}

type PlaybackInfoResponse struct {
	MediaSources  []MediaSourceInfo `json:"MediaSources"`
	PlaySessionId string            `json:"PlaySessionId,omitempty"`
	ErrorCode     string            `json:"ErrorCode,omitempty"`
}

type BaseItemDto struct {
	Name                   string            `json:"Name"`
	OriginalTitle          string            `json:"OriginalTitle,omitempty"`
	ServerId               string            `json:"ServerId"`
	Id                     string            `json:"Id"`
	Etag                   string            `json:"Etag,omitempty"`
	DateCreated            string            `json:"DateCreated,omitempty"`
	SortName               string            `json:"SortName,omitempty"`
	PremiereDate           string            `json:"PremiereDate,omitempty"`
	Overview               string            `json:"Overview,omitempty"`
	Taglines               []string          `json:"Taglines,omitempty"`
	ProductionYear         int               `json:"ProductionYear,omitempty"`
	OfficialRating         string            `json:"OfficialRating,omitempty"`
	CommunityRating        float64           `json:"CommunityRating,omitempty"`
	RunTimeTicks           int64             `json:"RunTimeTicks,omitempty"`
	PlayAccess             string            `json:"PlayAccess"`
	IsFolder               bool              `json:"IsFolder"`
	Type                   string            `json:"Type"`
	MediaType              string            `json:"MediaType,omitempty"`
	CollectionType         string            `json:"CollectionType,omitempty"`
	ParentId               string            `json:"ParentId,omitempty"`
	SeriesId               string            `json:"SeriesId,omitempty"`
	SeriesName             string            `json:"SeriesName,omitempty"`
	SeasonId               string            `json:"SeasonId,omitempty"`
	SeasonName             string            `json:"SeasonName,omitempty"`
	IndexNumber            *int              `json:"IndexNumber,omitempty"`
	ParentIndexNumber      *int              `json:"ParentIndexNumber,omitempty"`
	Genres                 []string          `json:"Genres,omitempty"`
	GenreItems             []NameGuidPair    `json:"GenreItems,omitempty"`
	Studios                []NameGuidPair    `json:"Studios,omitempty"`
	People                 []BaseItemPerson  `json:"People,omitempty"`
	ProviderIds            map[string]string `json:"ProviderIds,omitempty"`
	ImageTags              map[string]string `json:"ImageTags"`
	BackdropImageTags      []string          `json:"BackdropImageTags"`
	UserData               *UserItemDataDto  `json:"UserData,omitempty"`
	MediaSources           []MediaSourceInfo `json:"MediaSources,omitempty"`
	MediaStreams           []MediaStream     `json:"MediaStreams,omitempty"`
	LocationType           string            `json:"LocationType,omitempty"`
	VideoType              string            `json:"VideoType,omitempty"`
	Container              string            `json:"Container,omitempty"`
	HasSubtitles           bool              `json:"HasSubtitles,omitempty"`
	CanDownload            bool              `json:"CanDownload,omitempty"`
	CanDelete              bool              `json:"CanDelete,omitempty"`
	ChildCount             *int              `json:"ChildCount,omitempty"`
	SeriesPrimaryImageTag  string            `json:"SeriesPrimaryImageTag,omitempty"`
	PrimaryImageAspectRatio float64          `json:"PrimaryImageAspectRatio,omitempty"`
}

type QueryResult[T any] struct {
	Items            []T `json:"Items"`
	TotalRecordCount int `json:"TotalRecordCount"`
	StartIndex       int `json:"StartIndex"`
}

type SearchHint struct {
	ItemId            string   `json:"ItemId"`
	Id                string   `json:"Id"`
	Name              string   `json:"Name"`
	Type              string   `json:"Type"`
	MediaType         string   `json:"MediaType,omitempty"`
	ProductionYear    int      `json:"ProductionYear,omitempty"`
	PrimaryImageTag   string   `json:"PrimaryImageTag,omitempty"`
	ThumbImageTag     string   `json:"ThumbImageTag,omitempty"`
	BackdropImageTag  string   `json:"BackdropImageTag,omitempty"`
	RunTimeTicks      int64    `json:"RunTimeTicks,omitempty"`
	IsFolder          bool     `json:"IsFolder"`
	Series            string   `json:"Series,omitempty"`
	SeriesId          string   `json:"SeriesId,omitempty"`
	IndexNumber       *int     `json:"IndexNumber,omitempty"`
	ParentIndexNumber *int     `json:"ParentIndexNumber,omitempty"`
	MatchedTerm       string   `json:"MatchedTerm,omitempty"`
	Genres            []string `json:"Genres,omitempty"`
}

type SearchHintResult struct {
	SearchHints      []SearchHint `json:"SearchHints"`
	TotalRecordCount int          `json:"TotalRecordCount"`
}

type LibraryOptions struct {
	EnablePhotos                           bool     `json:"EnablePhotos"`
	EnableRealtimeMonitor                  bool     `json:"EnableRealtimeMonitor"`
	EnableChapterImageExtraction           bool     `json:"EnableChapterImageExtraction"`
	ExtractChapterImagesDuringLibraryScan  bool     `json:"ExtractChapterImagesDuringLibraryScan"`
	PathInfos                              []any    `json:"PathInfos,omitempty"`
}

type VirtualFolderInfo struct {
	Name               string         `json:"Name"`
	Locations          []string       `json:"Locations"`
	CollectionType     string         `json:"CollectionType,omitempty"`
	LibraryOptions     LibraryOptions `json:"LibraryOptions"`
	ItemId             string         `json:"ItemId"`
	PrimaryImageItemId string         `json:"PrimaryImageItemId,omitempty"`
	RefreshProgress    float64        `json:"RefreshProgress,omitempty"`
	RefreshStatus      string         `json:"RefreshStatus"`
}

type DisplayPreferencesDto struct {
	Id                 string            `json:"Id"`
	ViewType           string            `json:"ViewType,omitempty"`
	SortBy             string            `json:"SortBy,omitempty"`
	IndexBy            string            `json:"IndexBy,omitempty"`
	RememberIndexing   bool              `json:"RememberIndexing"`
	PrimaryImageHeight int               `json:"PrimaryImageHeight"`
	PrimaryImageWidth  int               `json:"PrimaryImageWidth"`
	CustomPrefs        map[string]string `json:"CustomPrefs"`
	ScrollDirection    string            `json:"ScrollDirection,omitempty"`
	ShowBackdrop       bool              `json:"ShowBackdrop"`
	RememberSorting    bool              `json:"RememberSorting"`
	SortOrder          string            `json:"SortOrder,omitempty"`
	ShowSidebar        bool              `json:"ShowSidebar"`
	Client             string            `json:"Client,omitempty"`
}

type CollectionCreationResult struct {
	Id string `json:"Id"`
}

type PlaylistCreationResult struct {
	Id string `json:"Id"`
}

type LocalizationOption struct {
	Name  string `json:"Name"`
	Value string `json:"Value"`
}

type BrandingConfiguration struct {
	LoginDisclaimer     string `json:"LoginDisclaimer"`
	CustomCss           string `json:"CustomCss"`
	SplashscreenEnabled bool   `json:"SplashscreenEnabled"`
}

type FileSystemEntryInfo struct {
	Name string `json:"Name"`
	Path string `json:"Path"`
	Type string `json:"Type"`
}

func jellyfinError(c echo.Context, status int, msg string) error {
	return c.JSON(status, map[string]string{
		"message": msg,
	})
}

func handleServiceError(c echo.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrSessionNotFound):
		return jellyfinError(c, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrAppPasswordRevoked):
		return jellyfinError(c, http.StatusUnauthorized, err.Error())
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrAccountDisabled), errors.Is(err, domain.ErrAccountPendingApproval), errors.Is(err, domain.ErrTranscodingForbidden):
		return jellyfinError(c, http.StatusForbidden, err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		return jellyfinError(c, http.StatusBadRequest, err.Error())
	default:
		return jellyfinError(c, http.StatusInternalServerError, err.Error())
	}
}

func deterministicUUID(seed string) string {
	sum := sha1.Sum([]byte("pequod:" + seed))
	return hex.EncodeToString(sum[:16]) // 32 lowercase hex chars
}

func formatJellyfinTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func mapUserToDto(u *domain.User, serverID string) UserDto {
	if u == nil {
		return UserDto{ServerId: serverID}
	}
	var lastLogin *string
	if u.LastLoginAt != nil {
		s := formatJellyfinTime(*u.LastLoginAt)
		lastLogin = &s
	}
	lastAct := formatJellyfinTime(u.UpdatedAt)
	if lastLogin != nil && u.LastLoginAt.After(u.UpdatedAt) {
		lastAct = *lastLogin
	}

	name := u.Username
	if strings.TrimSpace(u.DisplayName) != "" {
		name = u.DisplayName
	}

	return UserDto{
		Name:                      name,
		ServerId:                  serverID,
		Id:                        domain.NormalizeUUID(u.UUID),
		HasPassword:               true,
		HasConfiguredPassword:     true,
		HasConfiguredEasyPassword: false,
		EnableAutoLogin:           false,
		LastLoginDate:             lastLogin,
		LastActivityDate:          &lastAct,
		Configuration: UserConfiguration{
			PlayDefaultAudioTrack:      true,
			SubtitleMode:               "Default",
			OrderedViews:               []string{},
			LatestItemsExcludes:        []string{},
			MyMediaExcludes:            []string{},
			RememberAudioSelections:    true,
			RememberSubtitleSelections: true,
			EnableNextEpisodeAutoPlay:  true,
		},
		Policy: UserPolicy{
			IsAdministrator:                 u.IsAdmin(),
			IsHidden:                        false,
			IsDisabled:                      u.IsDisabled,
			EnableAllFolders:                u.IsAdmin() || u.Permissions.AllLibraries,
			EnabledFolders:                  []string{},
			EnableMediaPlayback:             true,
			EnableAudioPlaybackTranscoding:  u.Permissions.AllowTranscoding,
			EnableVideoPlaybackTranscoding:  u.Permissions.AllowTranscoding,
			EnablePlaybackRemuxing:          u.Permissions.AllowTranscoding || u.Permissions.AllowDirectPlay,
			EnableContentDownloading:        u.Permissions.AllowDownload,
			EnablePublicSharing:             false,
			RemoteClientBitrateLimit:        u.Permissions.MaxBitrate,
			AuthenticationProviderId:        "Jellyfin.Server.Implementations.Users.DefaultAuthenticationProvider",
			PasswordResetProviderId:         "Jellyfin.Server.Implementations.Users.DefaultPasswordResetProvider",
			SyncPlayAccess:                  "CreateAndJoinGroups",
			EnableRemoteAccess:              true,
			EnableCollectionManagement:      true,
			EnableSubtitleManagement:        false,
			ForceRemoteSourceTranscoding:    !u.Permissions.AllowDirectPlay,
		},
	}
}

func mapSessionToDto(s *domain.Session, u *domain.User, serverID string) SessionInfoDto {
	userID := ""
	userName := ""
	if u != nil {
		userID = domain.NormalizeUUID(u.UUID)
		userName = u.Username
	}
	client := s.ClientName
	if client == "" {
		client = "Jellyfin Client"
	}
	deviceName := s.DeviceName
	if deviceName == "" {
		deviceName = "Unknown Device"
	}
	deviceID := s.DeviceID
	if deviceID == "" {
		deviceID = s.ID
	}
	version := s.ClientVersion
	if version == "" {
		version = "1.0.0"
	}
	playableTypes := []string{"Audio", "Video"}
	return SessionInfoDto{
		PlayState: PlayerStateInfo{
			CanSeek:    true,
			RepeatMode: "RepeatNone",
		},
		AdditionalUsers: []any{},
		Capabilities: SessionCapabilitiesDto{
			PlayableMediaTypes:           playableTypes,
			SupportedCommands:            []string{},
			SupportsMediaControl:         false,
			SupportsPersistentIdentifier: true,
		},
		RemoteEndPoint:        s.RemoteAddr,
		PlayableMediaTypes:    playableTypes,
		Id:                    domain.NormalizeUUID(s.ID),
		UserId:                userID,
		UserName:              userName,
		Client:                client,
		LastActivityDate:      formatJellyfinTime(s.LastActivityAt),
		DeviceName:            deviceName,
		DeviceId:              deviceID,
		ApplicationVersion:    version,
		IsActive:              true,
		SupportsMediaControl:  false,
		SupportsRemoteControl: false,
		ServerId:              serverID,
		SupportedCommands:     []string{},
	}
}

func jellyfinCollectionType(libMediaType string) string {
	switch strings.ToLower(strings.TrimSpace(libMediaType)) {
	case domain.LibraryTypeSeries:
		return "tvshows"
	case domain.LibraryTypeMovies:
		return "movies"
	default:
		return "movies"
	}
}

func mapLibraryToViewDto(lib domain.MediaLibrary, serverID string) BaseItemDto {
	id := domain.NormalizeUUID(lib.UUID)
	return BaseItemDto{
		Name:              lib.Name,
		ServerId:          serverID,
		Id:                id,
		Etag:              id,
		DateCreated:       formatJellyfinTime(lib.CreatedAt),
		SortName:          strings.ToLower(lib.Name),
		PlayAccess:        "Full",
		IsFolder:          true,
		Type:              "CollectionFolder",
		CollectionType:    jellyfinCollectionType(lib.MediaType),
		ImageTags:         map[string]string{},
		BackdropImageTags: []string{},
		LocationType:      "FileSystem",
		UserData: &UserItemDataDto{
			Key:    id,
			ItemId: id,
		},
	}
}

func jellyfinTypeFromMediaType(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case domain.MediaTypeMovie:
		return "Movie"
	case domain.MediaTypeSeries:
		return "Series"
	case domain.MediaTypeSeason:
		return "Season"
	case domain.MediaTypeEpisode:
		return "Episode"
	default:
		return "Video"
	}
}

func mediaTypeFromJellyfinType(jt string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(jt)) {
	case "movie":
		return domain.MediaTypeMovie, true
	case "series":
		return domain.MediaTypeSeries, true
	case "season":
		return domain.MediaTypeSeason, true
	case "episode":
		return domain.MediaTypeEpisode, true
	default:
		return "", false
	}
}

func mapUserStateToDto(itemUUID string, st *domain.UserMediaState) UserItemDataDto {
	id := domain.NormalizeUUID(itemUUID)
	dto := UserItemDataDto{
		Key:    id,
		ItemId: id,
	}
	if st != nil {
		dto.PlaybackPositionTicks = st.PositionTicks
		dto.PlayCount = st.PlayCount
		dto.IsFavorite = st.IsFavorite
		dto.Played = st.Played
		if st.LastPlayedAt != nil {
			s := formatJellyfinTime(*st.LastPlayedAt)
			dto.LastPlayedDate = &s
		}
	}
	return dto
}

func mapMediaItemToDto(item domain.MediaItem, serverID string, user *domain.User, token string) BaseItemDto {
	itemUUID := domain.NormalizeUUID(item.UUID)
	jfType := jellyfinTypeFromMediaType(item.MediaType)
	isFolder := item.MediaType == domain.MediaTypeSeries || item.MediaType == domain.MediaTypeSeason

	mediaType := ""
	videoType := ""
	if !isFolder {
		mediaType = "Video"
		videoType = "VideoFile"
	}

	imageTags := make(map[string]string)
	var backdropTags []string
	var primaryThumbFallback string
	for _, art := range item.Artwork {
		switch strings.ToLower(art.ArtworkType) {
		case domain.ArtworkTypePrimary:
			if art.Tag != "" {
				imageTags["Primary"] = art.Tag
			}
		case domain.ArtworkTypeThumb:
			if art.Tag != "" {
				imageTags["Thumb"] = art.Tag
				primaryThumbFallback = art.Tag
			}
		case domain.ArtworkTypeLogo:
			if art.Tag != "" {
				imageTags["Logo"] = art.Tag
			}
		case domain.ArtworkTypeBanner:
			if art.Tag != "" {
				imageTags["Banner"] = art.Tag
			}
		case domain.ArtworkTypeBackdrop:
			if art.Tag != "" {
				backdropTags = append(backdropTags, art.Tag)
			}
		}
	}
	if _, hasPrimary := imageTags["Primary"]; !hasPrimary && primaryThumbFallback != "" {
		imageTags["Primary"] = primaryThumbFallback
	}
	if backdropTags == nil {
		backdropTags = []string{}
	}

	var genreItems []NameGuidPair
	for _, g := range item.Genres {
		genreItems = append(genreItems, NameGuidPair{
			Name: g,
			Id:   deterministicUUID("genre:" + strings.ToLower(g)),
		})
	}
	var studioItems []NameGuidPair
	for _, st := range item.Studios {
		studioItems = append(studioItems, NameGuidPair{
			Name: st,
			Id:   deterministicUUID("studio:" + strings.ToLower(st)),
		})
	}
	var people []BaseItemPerson
	for _, p := range item.People {
		pType := p.Type
		if pType == "" {
			pType = "Actor"
		}
		people = append(people, BaseItemPerson{
			Name: p.Name,
			Id:   deterministicUUID("person:" + strings.ToLower(p.Name)),
			Role: p.Role,
			Type: pType,
		})
	}

	providerIDs := make(map[string]string)
	if item.TMDBID != nil && *item.TMDBID > 0 {
		providerIDs["Tmdb"] = fmt.Sprint(*item.TMDBID)
	}
	if item.IMDBID != "" {
		providerIDs["Imdb"] = item.IMDBID
	}
	if item.TVDBID != nil && *item.TVDBID > 0 {
		providerIDs["Tvdb"] = fmt.Sprint(*item.TVDBID)
	}

	var premiereDate string
	if strings.TrimSpace(item.PremiereDate) != "" {
		if t, err := time.Parse("2006-01-02", strings.TrimSpace(item.PremiereDate)); err == nil {
			premiereDate = formatJellyfinTime(t)
		} else {
			premiereDate = item.PremiereDate
		}
	}

	var taglines []string
	if strings.TrimSpace(item.Tagline) != "" {
		taglines = []string{item.Tagline}
	}

	var indexNum, parentIndexNum *int
	switch item.MediaType {
	case domain.MediaTypeSeason:
		v := item.SeasonNumber
		indexNum = &v
	case domain.MediaTypeEpisode:
		ep := item.EpisodeNumber
		sn := item.SeasonNumber
		indexNum = &ep
		parentIndexNum = &sn
	}

	seriesUUID := domain.NormalizeUUID(item.SeriesUUID)
	seasonUUID := domain.NormalizeUUID(item.SeasonUUID)
	parentID := ""
	switch item.MediaType {
	case domain.MediaTypeSeason:
		parentID = seriesUUID
	case domain.MediaTypeEpisode:
		if seasonUUID != "" {
			parentID = seasonUUID
		} else {
			parentID = seriesUUID
		}
	}

	userData := mapUserStateToDto(itemUUID, item.UserState)

	var mediaSources []MediaSourceInfo
	var mediaStreams []MediaStream
	hasSubtitles := false
	if !isFolder && (len(item.Streams) > 0 || item.FilePath != "") {
		ms := buildMediaSourceInfo(item, user, token, "")
		mediaSources = []MediaSourceInfo{ms}
		mediaStreams = ms.MediaStreams
		for _, s := range ms.MediaStreams {
			if s.Type == "Subtitle" {
				hasSubtitles = true
				break
			}
		}
	}

	canDownload := user == nil || user.Permissions.AllowDownload

	dto := BaseItemDto{
		Name:              item.Title,
		OriginalTitle:     item.OriginalTitle,
		ServerId:          serverID,
		Id:                itemUUID,
		Etag:              itemUUID,
		DateCreated:       formatJellyfinTime(item.AddedAt),
		SortName:          item.SortTitle,
		PremiereDate:      premiereDate,
		Overview:          item.Overview,
		Taglines:          taglines,
		ProductionYear:    item.Year,
		OfficialRating:    item.OfficialRating,
		CommunityRating:   item.CommunityRating,
		RunTimeTicks:      item.RuntimeTicks,
		PlayAccess:        "Full",
		IsFolder:          isFolder,
		Type:              jfType,
		MediaType:         mediaType,
		ParentId:          parentID,
		SeriesId:          seriesUUID,
		SeriesName:        item.SeriesName,
		SeasonId:          seasonUUID,
		IndexNumber:       indexNum,
		ParentIndexNumber: parentIndexNum,
		Genres:            item.Genres,
		GenreItems:        genreItems,
		Studios:           studioItems,
		People:            people,
		ProviderIds:       providerIDs,
		ImageTags:         imageTags,
		BackdropImageTags: backdropTags,
		UserData:          &userData,
		MediaSources:      mediaSources,
		MediaStreams:      mediaStreams,
		LocationType:      "FileSystem",
		VideoType:         videoType,
		Container:         resolveItemContainer(item),
		HasSubtitles:      hasSubtitles,
		CanDownload:       canDownload,
		CanDelete:         false,
	}
	if item.Width > 0 && item.Height > 0 {
		dto.PrimaryImageAspectRatio = float64(item.Width) / float64(item.Height)
	}
	return dto
}

func resolveItemContainer(item domain.MediaItem) string {
	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(item.FilePath)), "."); ext != "" {
		switch ext {
		case "matroska":
			return "mkv"
		case "m4v":
			return "mp4"
		default:
			return ext
		}
	}
	raw := strings.ToLower(strings.TrimSpace(item.Container))
	if raw == "" {
		return "mp4"
	}
	tokens := strings.Split(raw, ",")
	for i := range tokens {
		tokens[i] = strings.TrimSpace(tokens[i])
	}
	if slices.Contains(tokens, "mp4") {
		return "mp4"
	}
	if slices.Contains(tokens, "matroska") || slices.Contains(tokens, "mkv") {
		return "mkv"
	}
	for _, tok := range tokens {
		if tok != "" {
			return tok
		}
	}
	return "mp4"
}

func buildMediaSourceInfo(item domain.MediaItem, user *domain.User, token string, playSessionID string) MediaSourceInfo {
	itemUUID := domain.NormalizeUUID(item.UUID)
	container := resolveItemContainer(item)

	allowDirectPlay := user == nil || user.Permissions.AllowDirectPlay
	allowTranscoding := user == nil || user.Permissions.AllowTranscoding

	streams, defAudio, defSub := buildMediaStreamDtos(itemUUID, item.Streams, token)

	if playSessionID == "" {
		playSessionID = domain.NewUUID()
	}

	var directStreamURL string
	if allowDirectPlay {
		directStreamURL = fmt.Sprintf("/Videos/%s/stream.%s?Static=true&MediaSourceId=%s", itemUUID, container, itemUUID)
		if token != "" {
			directStreamURL += "&api_key=" + url.QueryEscape(token)
		}
	}

	var transcodingURL string
	if allowTranscoding {
		transcodingURL = fmt.Sprintf("/Videos/%s/master.m3u8?PlaySessionId=%s&MediaSourceId=%s", itemUUID, url.QueryEscape(playSessionID), itemUUID)
		if token != "" {
			transcodingURL += "&api_key=" + url.QueryEscape(token)
		}
	}

	return MediaSourceInfo{
		Protocol:                   "File",
		Id:                         itemUUID,
		Path:                       item.FilePath,
		Type:                       "Default",
		Container:                  container,
		Size:                       item.FileSize,
		Name:                       item.Title,
		IsRemote:                   false,
		RunTimeTicks:               item.RuntimeTicks,
		Bitrate:                    item.Bitrate,
		SupportsTranscoding:        allowTranscoding,
		SupportsDirectStream:       allowDirectPlay,
		SupportsDirectPlay:         allowDirectPlay,
		SupportsProbing:            true,
		TranscodingUrl:             transcodingURL,
		TranscodingSubProtocol:     "hls",
		TranscodingContainer:       "ts",
		DirectStreamUrl:            directStreamURL,
		MediaStreams:               streams,
		MediaAttachments:           []any{},
		DefaultAudioStreamIndex:    defAudio,
		DefaultSubtitleStreamIndex: defSub,
		VideoType:                  "VideoFile",
	}
}

func buildMediaStreamDtos(itemUUID string, streams []domain.MediaStream, token string) ([]MediaStream, *int, *int) {
	out := make([]MediaStream, 0, len(streams))
	var defAudio, defSub *int
	for _, st := range streams {
		msType := "Video"
		switch strings.ToLower(st.StreamType) {
		case domain.StreamTypeAudio:
			msType = "Audio"
			if defAudio == nil || st.IsDefault {
				idx := st.StreamIndex
				defAudio = &idx
			}
		case domain.StreamTypeSubtitle:
			msType = "Subtitle"
			if defSub == nil || st.IsDefault {
				idx := st.StreamIndex
				defSub = &idx
			}
		default:
			msType = "Video"
		}

		displayTitle := st.Title
		if displayTitle == "" {
			parts := []string{}
			if st.Language != "" {
				parts = append(parts, strings.ToUpper(st.Language))
			}
			if st.Codec != "" {
				parts = append(parts, strings.ToUpper(st.Codec))
			}
			displayTitle = strings.Join(parts, " - ")
		}

		dto := MediaStream{
			Codec:        st.Codec,
			Language:     st.Language,
			Title:        st.Title,
			DisplayTitle: displayTitle,
			IsDefault:    st.IsDefault,
			IsForced:     st.IsForced,
			IsExternal:   st.IsExternal,
			Type:         msType,
			Index:        st.StreamIndex,
			Height:       st.Height,
			Width:        st.Width,
			BitRate:      st.Bitrate,
			Channels:     st.Channels,
			SampleRate:   st.SampleRate,
			PixelFormat:  st.PixelFormat,
			Profile:      st.Profile,
		}

		if msType == "Subtitle" {
			if !st.IsExternal && transcoder.IsImageSubtitleCodec(st.Codec) {
				dto.DeliveryMethod = "Encode"
			} else {
				dto.DeliveryMethod = "External"
				dto.SupportsExternalStream = true
				dl := fmt.Sprintf("/Videos/%s/%s/Subtitles/%d/Stream.vtt", itemUUID, itemUUID, st.StreamIndex)
				if token != "" {
					dl += "?api_key=" + url.QueryEscape(token)
				}
				dto.DeliveryUrl = dl
			}
		}

		out = append(out, dto)
	}
	return out, defAudio, defSub
}

func mapCollectionToDto(col domain.Collection, serverID string) BaseItemDto {
	id := domain.NormalizeUUID(col.UUID)
	return BaseItemDto{
		Name:              col.Name,
		ServerId:          serverID,
		Id:                id,
		Etag:              id,
		DateCreated:       formatJellyfinTime(col.CreatedAt),
		SortName:          strings.ToLower(col.Name),
		Overview:          col.Overview,
		PlayAccess:        "Full",
		IsFolder:          true,
		Type:              "BoxSet",
		ImageTags:         map[string]string{},
		BackdropImageTags: []string{},
		LocationType:      "FileSystem",
		UserData: &UserItemDataDto{
			Key:    id,
			ItemId: id,
		},
	}
}

func mapPlaylistToDto(pl domain.Playlist, serverID string) BaseItemDto {
	id := domain.NormalizeUUID(pl.UUID)
	return BaseItemDto{
		Name:              pl.Name,
		ServerId:          serverID,
		Id:                id,
		Etag:              id,
		DateCreated:       formatJellyfinTime(pl.CreatedAt),
		SortName:          strings.ToLower(pl.Name),
		PlayAccess:        "Full",
		IsFolder:          true,
		Type:              "Playlist",
		MediaType:         "Video",
		ImageTags:         map[string]string{},
		BackdropImageTags: []string{},
		LocationType:      "FileSystem",
		UserData: &UserItemDataDto{
			Key:    id,
			ItemId: id,
		},
	}
}

func serverIDFromDeps(deps HandlerDeps) string {
	if deps.Config != nil && deps.Config.ServerID != "" {
		return domain.NormalizeUUID(deps.Config.ServerID)
	}
	if deps.ServerService != nil {
		if info, err := deps.ServerService.GetServerInfo(); err == nil && info != nil && info.ServerID != "" {
			return domain.NormalizeUUID(info.ServerID)
		}
	}
	return ""
}
