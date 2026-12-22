package jellyfin

import (
	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type HandlerDeps struct {
	Config          *config.Config
	AuthService     services.AuthService
	UserService     services.UserService
	LibraryService  services.LibraryService
	MediaService    services.MediaService
	ImageService    services.ImageService
	ScannerService  services.ScannerService
	ActivityService services.ActivityService
	ServerService   services.ServerService
	DisplayPrefRepo repository.DisplayPreferenceRepository
}

func RegisterRoutes(g *echo.Group, deps HandlerDeps) {
	if g == nil {
		return
	}
	if deps.Config == nil {
		deps.Config = &config.Config{}
		deps.Config.ApplyDefaults()
	}

	jfMw := middleware.NewJellyfinMiddleware(deps.AuthService)

	sysH := newSystemHandler(deps)
	authH := newAuthHandler(deps)
	itemsH := newItemsHandler(deps)
	imgH := newImagesHandler(deps)
	playH := newPlaybackHandler(deps)
	udH := newUserDataHandler(deps, playH)
	colH := newCollectionsHandler(deps)
	wsH := newWebSocketHandler(deps)

	// --- Public routes (no token required) ---
	g.GET("/System/Info/Public", sysH.GetPublicSystemInfo)
	g.GET("/System/Ping", sysH.Ping)
	g.POST("/System/Ping", sysH.Ping)
	g.GET("/Branding/Configuration", sysH.GetBrandingConfiguration)
	g.GET("/Branding/Css", sysH.GetBrandingCss)
	g.GET("/QuickConnect/Enabled", sysH.GetQuickConnectEnabled)
	g.GET("/Localization/Options", sysH.GetLocalizationOptions)

	g.GET("/Users/Public", authH.GetPublicUsers)
	g.POST("/Users/AuthenticateByName", authH.AuthenticateByName)

	g.GET("/Items/:itemId/Images/:imageType", imgH.GetItemImage)
	g.HEAD("/Items/:itemId/Images/:imageType", imgH.GetItemImage)
	g.GET("/Items/:itemId/Images/:imageType/:imageIndex", imgH.GetItemImage)
	g.HEAD("/Items/:itemId/Images/:imageType/:imageIndex", imgH.GetItemImage)
	g.GET("/Users/:userId/Images/Primary", imgH.GetUserPrimaryImage)
	g.HEAD("/Users/:userId/Images/Primary", imgH.GetUserPrimaryImage)

	// --- Authenticated routes (JellyfinMiddleware.RequireAuth) ---
	auth := g.Group("", jfMw.RequireAuth)

	auth.GET("/System/Info", sysH.GetSystemInfo)

	auth.GET("/Users/Me", authH.GetCurrentUser)
	auth.GET("/Users/:userId", authH.GetUserByID)
	auth.POST("/Sessions/Logout", authH.Logout)
	auth.POST("/Sessions/Capabilities", authH.PostCapabilities)
	auth.POST("/Sessions/Capabilities/Full", authH.PostCapabilities)
	auth.GET("/Sessions", authH.GetSessions)

	auth.GET("/Users/:userId/Views", itemsH.GetUserViews)
	auth.GET("/UserViews", itemsH.GetUserViews)
	auth.GET("/Library/VirtualFolders", itemsH.GetVirtualFolders)

	auth.GET("/Users/:userId/Items/Latest", itemsH.GetLatest)
	auth.GET("/Users/:userId/Items/Resume", itemsH.GetResume)
	auth.GET("/Users/:userId/Items/:itemId/UserData", udH.GetUserData)
	auth.GET("/Users/:userId/Items/:itemId", itemsH.GetItem)
	auth.GET("/Users/:userId/Items", itemsH.GetItems)

	auth.GET("/Items/Latest", itemsH.GetLatest)
	auth.GET("/Items/Filters", itemsH.GetFilters)
	auth.GET("/Items/Filters2", itemsH.GetFilters)
	auth.GET("/UserItems/Resume", itemsH.GetResume)
	auth.GET("/UserItems/:itemId/UserData", udH.GetUserData)

	auth.GET("/Items/:itemId/PlaybackInfo", playH.GetPlaybackInfo)
	auth.POST("/Items/:itemId/PlaybackInfo", playH.GetPlaybackInfo)
	auth.GET("/Items/:itemId/Download", playH.DownloadItem)
	auth.HEAD("/Items/:itemId/Download", playH.DownloadItem)
	auth.GET("/Items/:itemId/Similar", itemsH.GetSimilar)
	auth.GET("/Items/:itemId", itemsH.GetItem)
	auth.GET("/Items", itemsH.GetItems)

	auth.GET("/Shows/NextUp", itemsH.GetNextUp)
	auth.GET("/Shows/:seriesId/Seasons", itemsH.GetSeasons)
	auth.GET("/Shows/:seriesId/Episodes", itemsH.GetEpisodes)

	auth.GET("/Search/Hints", itemsH.GetSearchHints)
	auth.GET("/Genres", itemsH.GetGenres)
	auth.GET("/Persons", itemsH.GetPersons)

	// Playback routes: register master.m3u8 / main.m3u8 BEFORE :streamTarget so HEAD does not fall through.
	auth.DELETE("/Videos/ActiveEncodings", playH.DeleteActiveEncodings)
	auth.GET("/Videos/:itemId/master.m3u8", playH.GetMasterPlaylist)
	auth.HEAD("/Videos/:itemId/master.m3u8", playH.GetMasterPlaylist)
	auth.GET("/Videos/:itemId/main.m3u8", playH.GetMasterPlaylist)
	auth.HEAD("/Videos/:itemId/main.m3u8", playH.GetMasterPlaylist)
	auth.GET("/Videos/:itemId/hls1/:playlistId/:segment", playH.GetHLSSegment)
	auth.GET("/Videos/:itemId/:mediaSourceId/Subtitles/:index/:streamFile", playH.GetSubtitle)
	auth.GET("/Videos/:itemId/:streamTarget", playH.DirectStream)
	auth.HEAD("/Videos/:itemId/:streamTarget", playH.DirectStream)

	// UserData & DisplayPreferences
	auth.POST("/Sessions/Playing", udH.ReportPlaybackStart)
	auth.POST("/Sessions/Playing/Progress", udH.ReportPlaybackProgress)
	auth.POST("/Sessions/Playing/Stopped", udH.ReportPlaybackStopped)

	auth.POST("/Users/:userId/PlayedItems/:itemId", udH.MarkPlayed)
	auth.DELETE("/Users/:userId/PlayedItems/:itemId", udH.UnmarkPlayed)
	auth.POST("/UserPlayedItems/:itemId", udH.MarkPlayed)
	auth.DELETE("/UserPlayedItems/:itemId", udH.UnmarkPlayed)

	auth.POST("/Users/:userId/FavoriteItems/:itemId", udH.MarkFavorite)
	auth.DELETE("/Users/:userId/FavoriteItems/:itemId", udH.UnmarkFavorite)
	auth.POST("/UserFavoriteItems/:itemId", udH.MarkFavorite)
	auth.DELETE("/UserFavoriteItems/:itemId", udH.UnmarkFavorite)

	auth.GET("/DisplayPreferences/:displayPreferencesId", udH.GetDisplayPreferences)
	auth.POST("/DisplayPreferences/:displayPreferencesId", udH.UpdateDisplayPreferences)

	// Collections & Playlists
	auth.POST("/Collections", colH.CreateCollection)
	auth.POST("/Collections/:collectionId/Items", colH.AddCollectionItems)
	auth.DELETE("/Collections/:collectionId/Items", colH.RemoveCollectionItems)

	auth.POST("/Playlists", colH.CreatePlaylist)
	auth.GET("/Playlists/:playlistId/Items", colH.GetPlaylistItems)
	auth.POST("/Playlists/:playlistId/Items", colH.AddPlaylistItems)
	auth.DELETE("/Playlists/:playlistId/Items", colH.RemovePlaylistItems)

	// WebSocket
	auth.GET("/socket", wsH.HandleSocket)

	// --- Admin-only routes (JellyfinMiddleware.RequireAdmin) ---
	admin := g.Group("", jfMw.RequireAdmin)
	admin.POST("/Library/Refresh", itemsH.RefreshLibraries)
	admin.GET("/Environment/DirectoryContents", sysH.GetDirectoryContents)
}
