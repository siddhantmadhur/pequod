package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/repository/sqlite"
	"github.com/siddhantmadhur/pequod/internal/server"
	"github.com/siddhantmadhur/pequod/internal/services"
)

func main() {
	var cfg config.Config
	cfg.PersistentDir = config.ResolvePersistentDir()

	if err := cfg.Read(); err != nil {
		log.Fatalf("[ERROR]: Config could not be read: %v", err)
	}

	// 1. Initialize SQLite Database Connection Pool
	db, err := sqlite.InitDB(cfg.PersistentDir)
	if err != nil {
		log.Fatalf("[ERROR]: Failed to connect to SQLite database: %v", err)
	}

	// 2. Initialize Repository Layer (all 14 SQLite repositories)
	userRepo := sqlite.NewUserRepository(db)
	oauthRepo := sqlite.NewOAuthRepository(db)
	inviteRepo := sqlite.NewInviteRepository(db)
	appPassRepo := sqlite.NewAppPasswordRepository(db)
	sessionRepo := sqlite.NewSessionRepository(db)
	libraryRepo := sqlite.NewLibraryRepository(db)
	itemRepo := sqlite.NewMediaItemRepository(db)
	streamRepo := sqlite.NewMediaStreamRepository(db)
	artworkRepo := sqlite.NewArtworkRepository(db)
	stateRepo := sqlite.NewUserMediaStateRepository(db)
	collectionRepo := sqlite.NewCollectionRepository(db)
	playlistRepo := sqlite.NewPlaylistRepository(db)
	activityRepo := sqlite.NewActivityRepository(db)
	displayPrefRepo := sqlite.NewDisplayPreferenceRepository(db)

	// 3. Initialize Service Layer in dependency order
	activitySvc := services.NewActivityService(activityRepo)
	serverSvc := services.NewServerService(&cfg)
	authSvc := services.NewAuthService(userRepo, sessionRepo, appPassRepo, inviteRepo, activitySvc, cfg.SecretKey)
	oauthSvc := services.NewOAuthService(&cfg, userRepo, oauthRepo, inviteRepo, authSvc, activitySvc)
	userSvc := services.NewUserService(userRepo, inviteRepo, sessionRepo, activitySvc)
	imageSvc := services.NewImageService(artworkRepo, cfg.CacheDir)
	scannerSvc := services.NewScannerService(itemRepo, streamRepo, artworkRepo, libraryRepo, imageSvc, activitySvc, nil)
	watcherSvc := services.NewWatcherService(libraryRepo, scannerSvc, cfg.ScanIntervalMinutes)
	librarySvc := services.NewLibraryService(
		libraryRepo,
		itemRepo,
		streamRepo,
		artworkRepo,
		stateRepo,
		collectionRepo,
		playlistRepo,
		userRepo,
		scannerSvc,
		watcherSvc,
	)
	mediaSvc := services.NewMediaService(itemRepo, streamRepo, userRepo, activitySvc, &cfg)

	// 4. Start background watcher & media session idle reaper
	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	if err := watcherSvc.Start(rootCtx); err != nil {
		log.Printf("[WARN]: Failed to start library watcher: %v", err)
	}
	go mediaSvc.StartReaper(rootCtx)

	// 5. Initialize HTTP Presentation Layer & Server
	srv := server.New(server.ServerParams{
		Config:          &cfg,
		AuthService:     authSvc,
		OAuthService:    oauthSvc,
		UserService:     userSvc,
		ActivityService: activitySvc,
		ServerService:   serverSvc,
		LibraryService:  librarySvc,
		MediaService:    mediaSvc,
		ImageService:    imageSvc,
		ScannerService:  scannerSvc,
		DisplayPrefRepo: displayPrefRepo,
	})

	serverErrCh := make(chan error, 1)
	go func() {
		log.Printf("[INFO]: Starting Pequod Media Server on port %d...", cfg.Port)
		if err := srv.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	// 6. Wait for termination signal or fatal server error and shut down gracefully
	sigCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	select {
	case <-sigCtx.Done():
		log.Println("[INFO]: Shutdown signal received, stopping Pequod Media Server...")
	case err := <-serverErrCh:
		if err != nil {
			log.Printf("[ERROR]: HTTP server error: %v", err)
		}
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[WARN]: HTTP server shutdown error: %v", err)
	}

	cancelRoot()

	if err := watcherSvc.Stop(); err != nil {
		log.Printf("[WARN]: Failed to stop library watcher cleanly: %v", err)
	}
	mediaSvc.StopAllSessions()

	if err := db.Close(); err != nil {
		log.Printf("[WARN]: Database close error: %v", err)
	}

	log.Println("[INFO]: Pequod Media Server stopped.")
}
