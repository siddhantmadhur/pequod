package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/labstack/echo/v4"
	echoMiddleware "github.com/labstack/echo/v4/middleware"
	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/handlers"
	"github.com/siddhantmadhur/pequod/internal/handlers/jellyfin"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/services"
	"github.com/siddhantmadhur/pequod/web"
)

type Server struct {
	Echo   *echo.Echo
	Config *config.Config
}

type ServerParams struct {
	Config          *config.Config
	AuthService     services.AuthService
	OAuthService    services.OAuthService
	UserService     services.UserService
	ActivityService services.ActivityService
	ServerService   services.ServerService
	LibraryService  services.LibraryService
	MediaService    services.MediaService
	ImageService    services.ImageService
	ScannerService  services.ScannerService
	DisplayPrefRepo repository.DisplayPreferenceRepository
}

func New(params ServerParams) *Server {
	cfg := params.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	cfg.ApplyDefaults()

	e := echo.New()
	e.HideBanner = true

	e.Use(middleware.Logger)
	e.Use(echoMiddleware.CORSWithConfig(echoMiddleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{
			http.MethodGet,
			http.MethodHead,
			http.MethodPut,
			http.MethodPatch,
			http.MethodPost,
			http.MethodDelete,
			http.MethodOptions,
		},
		AllowHeaders: []string{
			"Origin",
			"Content-Type",
			"Accept",
			"Authorization",
			"X-Emby-Authorization",
			"X-Emby-Token",
			"X-MediaBrowser-Token",
			"Client-Name",
		},
	}))

	authMw := middleware.NewAuthMiddleware(params.AuthService, params.ServerService)

	authHandler := handlers.NewAuthHandler(params.AuthService, params.OAuthService, params.ServerService)
	userHandler := handlers.NewUserHandler(
		params.UserService,
		params.AuthService,
		params.OAuthService,
		params.ActivityService,
		params.MediaService,
	)
	serverHandler := handlers.NewServerHandler(params.AuthService, params.ServerService, params.LibraryService)
	libraryHandler := handlers.NewLibraryHandler(params.LibraryService)
	mediaHandler := handlers.NewMediaHandler(params.MediaService, params.ImageService, params.LibraryService)

	handlers.RegisterRoutes(handlers.RouteConfig{
		Echo:           e,
		AuthHandler:    authHandler,
		UserHandler:    userHandler,
		ServerHandler:  serverHandler,
		LibraryHandler: libraryHandler,
		MediaHandler:   mediaHandler,
		AuthMiddleware: authMw,
		RegisterExtraRoutes: func(e *echo.Echo) {
			jellyfinBase := cfg.JellyfinBasePath
			jellyfin.RegisterRoutes(e.Group(jellyfinBase), jellyfin.HandlerDeps{
				Config:          cfg,
				AuthService:     params.AuthService,
				UserService:     params.UserService,
				LibraryService:  params.LibraryService,
				MediaService:    params.MediaService,
				ImageService:    params.ImageService,
				ScannerService:  params.ScannerService,
				ActivityService: params.ActivityService,
				ServerService:   params.ServerService,
				DisplayPrefRepo: params.DisplayPrefRepo,
			})

			distFS, err := fs.Sub(web.DistFS, "dist")
			if err != nil {
				return
			}
			spaHandler := newSPAHandler(distFS, jellyfinBase)
			e.GET("/", spaHandler)
			e.HEAD("/", spaHandler)
			e.GET("/*", spaHandler)
			e.HEAD("/*", spaHandler)
		},
	})

	return &Server{
		Echo:   e,
		Config: cfg,
	}
}

func (s *Server) Start() error {
	return s.Echo.Start(fmt.Sprintf(":%d", s.Config.Port))
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil || s.Echo == nil {
		return nil
	}
	return s.Echo.Shutdown(ctx)
}

func newSPAHandler(distFS fs.FS, jellyfinBasePath string) echo.HandlerFunc {
	return func(c echo.Context) error {
		reqPath := c.Request().URL.Path
		if isReservedPrefix(reqPath, jellyfinBasePath) {
			return echo.ErrNotFound
		}

		cleanPath := path.Clean("/" + reqPath)
		relPath := strings.TrimPrefix(cleanPath, "/")

		if relPath != "" && relPath != "index.html" {
			if info, err := fs.Stat(distFS, relPath); err == nil && !info.IsDir() {
				return serveFSFile(c, distFS, relPath)
			}
			// Do not mask missing static assets under /assets/ with index.html
			if strings.HasPrefix(relPath, "assets/") {
				return echo.ErrNotFound
			}
		}

		return serveFSFile(c, distFS, "index.html")
	}
}

func isReservedPrefix(reqPath string, jellyfinBasePath string) bool {
	if reqPath == "/api" || strings.HasPrefix(reqPath, "/api/") {
		return true
	}
	if jellyfinBasePath != "" && jellyfinBasePath != "/" {
		if reqPath == jellyfinBasePath || strings.HasPrefix(reqPath, jellyfinBasePath+"/") {
			return true
		}
	}
	return false
}

func serveFSFile(c echo.Context, fsys fs.FS, filePath string) error {
	f, err := fsys.Open(filePath)
	if err != nil {
		return echo.ErrNotFound
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return echo.ErrNotFound
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(c.Response(), c.Request(), info.Name(), info.ModTime(), rs)
		return nil
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	http.ServeContent(c.Response(), c.Request(), info.Name(), info.ModTime(), bytes.NewReader(data))
	return nil
}
