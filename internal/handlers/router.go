package handlers

import (
	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

type RouteConfig struct {
	Echo                *echo.Echo
	AuthHandler         *AuthHandler
	UserHandler         *UserHandler
	ServerHandler       *ServerHandler
	LibraryHandler      *LibraryHandler
	MediaHandler        *MediaHandler
	AuthMiddleware      *middleware.AuthMiddleware
	RegisterExtraRoutes func(e *echo.Echo)
}

func RegisterRoutes(cfg RouteConfig) {
	e := cfg.Echo
	authMw := cfg.AuthMiddleware
	v1 := e.Group("/api/v1")

	// Wizard & Server routes
	if cfg.ServerHandler != nil {
		v1.GET("/server/info", cfg.ServerHandler.GetServerInformation)
		v1.GET("/server/folders", cfg.ServerHandler.GetPathFolders, authMw.RequireAdminOrWizard)
		v1.POST("/wizard/setup", cfg.ServerHandler.WizardSetup, authMw.RequireWizardActive)
		v1.POST("/wizard/finish", cfg.ServerHandler.FinishWizard, authMw.RequireAdminOrWizard)
	}

	// Auth & OAuth routes
	if cfg.AuthHandler != nil {
		v1.POST("/auth/login", cfg.AuthHandler.Login)
		v1.POST("/auth/refresh", cfg.AuthHandler.RefreshToken)
		v1.POST("/auth/logout", cfg.AuthHandler.Logout, authMw.RequireAuth)
		v1.POST("/auth/register", cfg.AuthHandler.Register)
		v1.GET("/auth/oauth/providers", cfg.AuthHandler.ListOAuthProviders)
		v1.GET("/auth/oauth/:provider/start", cfg.AuthHandler.OAuthStart)
		v1.GET("/auth/oauth/:provider/callback", cfg.AuthHandler.OAuthCallback)
	}

	// Current User & Admin routes
	if cfg.UserHandler != nil {
		v1.GET("/auth/invites/:token", cfg.UserHandler.GetInviteSummary)

		v1.GET("/users/me", cfg.UserHandler.GetMe, authMw.RequireAuth)
		v1.PATCH("/users/me", cfg.UserHandler.UpdateMe, authMw.RequireAuth)
		v1.POST("/users/me/password", cfg.UserHandler.ChangePassword, authMw.RequireApprovedAuth)
		v1.GET("/users/me/oauth", cfg.UserHandler.GetMyOAuth, authMw.RequireAuth)
		v1.GET("/users/me/oauth/:provider/start", cfg.UserHandler.StartLinkOAuth, authMw.RequireApprovedAuth)
		v1.DELETE("/users/me/oauth/:provider", cfg.UserHandler.UnlinkOAuth, authMw.RequireApprovedAuth)
		v1.GET("/users/me/jellyfin-passwords", cfg.UserHandler.ListAppPasswords, authMw.RequireApprovedAuth)
		v1.POST("/users/me/jellyfin-passwords", cfg.UserHandler.CreateAppPassword, authMw.RequireApprovedAuth)
		v1.DELETE("/users/me/jellyfin-passwords/:id", cfg.UserHandler.RevokeAppPassword, authMw.RequireApprovedAuth)
		v1.GET("/users/me/sessions", cfg.UserHandler.ListMySessions, authMw.RequireApprovedAuth)
		v1.DELETE("/users/me/sessions/:id", cfg.UserHandler.RevokeMySession, authMw.RequireApprovedAuth)
		v1.GET("/users/me/history", cfg.UserHandler.GetMyHistory, authMw.RequireApprovedAuth)

		v1.GET("/admin/users", cfg.UserHandler.ListUsers, authMw.RequireAdmin)
		v1.POST("/admin/users", cfg.UserHandler.CreateUser, authMw.RequireAdmin)
		v1.PATCH("/admin/users/:id", cfg.UserHandler.UpdateUser, authMw.RequireAdmin)
		v1.DELETE("/admin/users/:id", cfg.UserHandler.DeleteUser, authMw.RequireAdmin)
		v1.PUT("/admin/users/:id/libraries", cfg.UserHandler.SetUserLibraries, authMw.RequireAdmin)
		v1.POST("/admin/users/:id/approve", cfg.UserHandler.ApproveUser, authMw.RequireAdmin)
		v1.GET("/admin/invites", cfg.UserHandler.ListInvites, authMw.RequireAdmin)
		v1.POST("/admin/invites", cfg.UserHandler.CreateInvite, authMw.RequireAdmin)
		v1.DELETE("/admin/invites/:id", cfg.UserHandler.RevokeInvite, authMw.RequireAdmin)
		v1.GET("/admin/activity", cfg.UserHandler.ListActivity, authMw.RequireAdmin)
		v1.GET("/admin/stats", cfg.UserHandler.GetStats, authMw.RequireAdmin)
		v1.GET("/admin/streaming/sessions", cfg.UserHandler.ListStreamingSessions, authMw.RequireAdmin)
		v1.DELETE("/admin/streaming/sessions/:id", cfg.UserHandler.StopStreamingSession, authMw.RequireAdmin)
	}

	// Libraries, Items, Collections & Playlists routes
	if cfg.LibraryHandler != nil {
		v1.GET("/libraries", cfg.LibraryHandler.GetLibraries, authMw.RequireAuthOrWizard)
		v1.POST("/libraries", cfg.LibraryHandler.AddLibrary, authMw.RequireAdminOrWizard)
		v1.PATCH("/libraries/:id", cfg.LibraryHandler.UpdateLibrary, authMw.RequireAdmin)
		v1.DELETE("/libraries/:id", cfg.LibraryHandler.DeleteLibrary, authMw.RequireAdmin)
		v1.POST("/libraries/:id/scan", cfg.LibraryHandler.TriggerScan, authMw.RequireAdmin)

		v1.GET("/items", cfg.LibraryHandler.QueryItems, authMw.RequireApprovedAuth)
		v1.GET("/items/continue-watching", cfg.LibraryHandler.GetContinueWatching, authMw.RequireApprovedAuth)
		v1.GET("/items/next-up", cfg.LibraryHandler.GetNextUp, authMw.RequireApprovedAuth)
		v1.GET("/items/latest", cfg.LibraryHandler.GetLatest, authMw.RequireApprovedAuth)
		v1.GET("/items/:id", cfg.LibraryHandler.GetItem, authMw.RequireApprovedAuth)
		v1.GET("/items/:id/children", cfg.LibraryHandler.GetItemChildren, authMw.RequireApprovedAuth)
		v1.GET("/search", cfg.LibraryHandler.Search, authMw.RequireApprovedAuth)

		v1.PUT("/items/:id/progress", cfg.LibraryHandler.UpdateProgress, authMw.RequireApprovedAuth)
		v1.POST("/items/:id/played", cfg.LibraryHandler.MarkPlayed, authMw.RequireApprovedAuth)
		v1.DELETE("/items/:id/played", cfg.LibraryHandler.MarkUnplayed, authMw.RequireApprovedAuth)
		v1.POST("/items/:id/favorite", cfg.LibraryHandler.MarkFavorite, authMw.RequireApprovedAuth)
		v1.DELETE("/items/:id/favorite", cfg.LibraryHandler.UnmarkFavorite, authMw.RequireApprovedAuth)

		v1.GET("/collections", cfg.LibraryHandler.ListCollections, authMw.RequireApprovedAuth)
		v1.POST("/collections", cfg.LibraryHandler.CreateCollection, authMw.RequireApprovedAuth)
		v1.GET("/collections/:id", cfg.LibraryHandler.GetCollection, authMw.RequireApprovedAuth)
		v1.DELETE("/collections/:id", cfg.LibraryHandler.DeleteCollection, authMw.RequireApprovedAuth)
		v1.POST("/collections/:id/items", cfg.LibraryHandler.AddCollectionItems, authMw.RequireApprovedAuth)
		v1.DELETE("/collections/:id/items", cfg.LibraryHandler.RemoveCollectionItems, authMw.RequireApprovedAuth)

		v1.GET("/playlists", cfg.LibraryHandler.ListPlaylists, authMw.RequireApprovedAuth)
		v1.POST("/playlists", cfg.LibraryHandler.CreatePlaylist, authMw.RequireApprovedAuth)
		v1.GET("/playlists/:id", cfg.LibraryHandler.GetPlaylist, authMw.RequireApprovedAuth)
		v1.DELETE("/playlists/:id", cfg.LibraryHandler.DeletePlaylist, authMw.RequireApprovedAuth)
		v1.POST("/playlists/:id/items", cfg.LibraryHandler.AddPlaylistItems, authMw.RequireApprovedAuth)
		v1.DELETE("/playlists/:id/items", cfg.LibraryHandler.RemovePlaylistItems, authMw.RequireApprovedAuth)
	}

	// Streaming, Subtitles & Images routes
	if cfg.MediaHandler != nil {
		v1.POST("/media/:id/playback", cfg.MediaHandler.GetPlaybackInfo, authMw.RequireApprovedAuth)
		v1.GET("/media/:id/streams/:sessionId/master.m3u8", cfg.MediaHandler.GetMasterPlaylist, authMw.RequireStreamAuth)
		v1.GET("/media/:id/streams/:sessionId/:segment/stream.ts", cfg.MediaHandler.GetStreamFile, authMw.RequireStreamAuth)
		v1.DELETE("/media/streams/:sessionId", cfg.MediaHandler.StopSession, authMw.RequireApprovedAuth)
		v1.GET("/media/:id/direct/:fileName", cfg.MediaHandler.GetDirectPlayVideo, authMw.RequireStreamAuth)
		v1.GET("/media/:id/subtitles/:streamSpec", cfg.MediaHandler.GetSubtitle, authMw.RequireStreamAuth)
		v1.GET("/media/:id/images/:type", cfg.MediaHandler.GetImage)
	}

	// Extra routes (Jellyfin compat layer & embedded SPA fallback)
	if cfg.RegisterExtraRoutes != nil {
		cfg.RegisterExtraRoutes(e)
	}
}
