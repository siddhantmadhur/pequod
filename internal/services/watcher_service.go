package services

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

const watcherDebounceDuration = 3 * time.Second

type WatcherService interface {
	Start(ctx context.Context) error
	Stop() error
	AddLibrary(lib *domain.MediaLibrary) error
	RemoveLibrary(libraryID int64) error
}

type watcherService struct {
	libRepo             repository.LibraryRepository
	scannerSvc          ScannerService
	scanIntervalMinutes int
	debounceDuration    time.Duration

	mu           sync.Mutex
	watcher      *fsnotify.Watcher
	running      bool
	runCtx       context.Context
	cancel       context.CancelFunc
	doneCh       chan struct{}
	watchedPaths map[string]int64               // clean dir path -> libraryID
	libraries    map[int64]*domain.MediaLibrary // libraryID -> library
	timers       map[int64]*time.Timer          // libraryID -> debounce timer
	scanning     map[int64]bool                 // libraryID -> scan in progress
	wg           sync.WaitGroup
}

func NewWatcherService(
	libRepo repository.LibraryRepository,
	scannerSvc ScannerService,
	scanIntervalMinutes int,
) WatcherService {
	if scanIntervalMinutes <= 0 {
		scanIntervalMinutes = 60
	}
	return &watcherService{
		libRepo:             libRepo,
		scannerSvc:          scannerSvc,
		scanIntervalMinutes: scanIntervalMinutes,
		debounceDuration:    watcherDebounceDuration,
		watchedPaths:        make(map[string]int64),
		libraries:           make(map[int64]*domain.MediaLibrary),
		timers:              make(map[int64]*time.Timer),
		scanning:            make(map[int64]bool),
	}
}

func (w *watcherService) Start(ctx context.Context) error {
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return nil
	}

	fsWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		w.mu.Unlock()
		return err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	doneCh := make(chan struct{})

	w.watcher = fsWatcher
	w.running = true
	w.runCtx = runCtx
	w.cancel = cancel
	w.doneCh = doneCh
	w.watchedPaths = make(map[string]int64)
	w.libraries = make(map[int64]*domain.MediaLibrary)
	w.timers = make(map[int64]*time.Timer)
	w.scanning = make(map[int64]bool)
	w.mu.Unlock()

	if w.libRepo != nil {
		libs, err := w.libRepo.GetAll(runCtx)
		if err != nil {
			_ = w.Stop()
			return err
		}
		for i := range libs {
			lib := libs[i]
			if lib.ScanEnabled {
				if addErr := w.AddLibrary(&lib); addErr != nil {
					log.Printf("[WARN]: watcher failed to watch library %q (%s): %v", lib.Name, lib.DevicePath, addErr)
				}
			}
		}
	}

	w.wg.Add(1)
	go w.eventLoop(runCtx, fsWatcher, doneCh)
	return nil
}

func (w *watcherService) Stop() error {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return nil
	}
	w.running = false
	cancel := w.cancel
	fsWatcher := w.watcher
	doneCh := w.doneCh
	for id, t := range w.timers {
		t.Stop()
		delete(w.timers, id)
	}
	w.watcher = nil
	w.cancel = nil
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	var closeErr error
	if fsWatcher != nil {
		closeErr = fsWatcher.Close()
	}
	if doneCh != nil {
		<-doneCh
	}
	w.wg.Wait()
	return closeErr
}

func (w *watcherService) AddLibrary(lib *domain.MediaLibrary) error {
	if lib == nil || !lib.ScanEnabled || strings.TrimSpace(lib.DevicePath) == "" {
		return nil
	}

	cleanRoot := filepath.Clean(lib.DevicePath)
	info, err := os.Stat(cleanRoot)
	if err != nil || !info.IsDir() {
		return err
	}

	libCopy := *lib
	libCopy.DevicePath = cleanRoot

	w.mu.Lock()
	if !w.running || w.watcher == nil {
		w.libraries[libCopy.ID] = &libCopy
		w.mu.Unlock()
		return nil
	}
	w.libraries[libCopy.ID] = &libCopy
	w.mu.Unlock()

	return w.addDirRecursive(libCopy.ID, cleanRoot)
}

func (w *watcherService) RemoveLibrary(libraryID int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if t, ok := w.timers[libraryID]; ok {
		t.Stop()
		delete(w.timers, libraryID)
	}
	delete(w.libraries, libraryID)

	for p, id := range w.watchedPaths {
		if id == libraryID {
			if w.watcher != nil {
				_ = w.watcher.Remove(p)
			}
			delete(w.watchedPaths, p)
		}
	}
	return nil
}

func (w *watcherService) addDirRecursive(libraryID int64, root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != root && strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}

		cleanPath := filepath.Clean(path)
		w.mu.Lock()
		fsWatcher := w.watcher
		running := w.running
		_, alreadyWatched := w.watchedPaths[cleanPath]
		if running && fsWatcher != nil && !alreadyWatched {
			if err := fsWatcher.Add(cleanPath); err != nil {
				w.mu.Unlock()
				return nil
			}
			w.watchedPaths[cleanPath] = libraryID
		}
		w.mu.Unlock()
		return nil
	})
}

func (w *watcherService) eventLoop(ctx context.Context, fsWatcher *fsnotify.Watcher, doneCh chan struct{}) {
	defer close(doneCh)
	defer w.wg.Done()

	interval := time.Duration(w.scanIntervalMinutes) * time.Minute
	if interval <= 0 {
		interval = 60 * time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-fsWatcher.Events:
			if !ok {
				return
			}
			w.handleEvent(event)

		case err, ok := <-fsWatcher.Errors:
			if !ok {
				return
			}
			log.Printf("[WARN]: fsnotify watcher error: %v", err)

		case <-ticker.C:
			w.wg.Add(1)
			go func() {
				defer w.wg.Done()
				w.scanAllEnabled(ctx)
			}()
		}
	}
}

func (w *watcherService) handleEvent(event fsnotify.Event) {
	if event.Name == "" {
		return
	}
	base := filepath.Base(event.Name)
	if strings.HasPrefix(base, ".") {
		return
	}

	// Ignore Chmod-only events to avoid noisy spurious scans.
	if event.Op == fsnotify.Chmod {
		return
	}

	if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
		w.evictWatchedPath(event.Name)
	}

	libID, ok := w.resolveLibraryID(event.Name)
	if !ok {
		return
	}

	if event.Has(fsnotify.Create) {
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
			_ = w.addDirRecursive(libID, filepath.Clean(event.Name))
		}
	}

	w.scheduleDebouncedScan(libID)
}

func (w *watcherService) evictWatchedPath(eventPath string) {
	cleanPath := filepath.Clean(eventPath)
	prefix := cleanPath + string(filepath.Separator)

	w.mu.Lock()
	defer w.mu.Unlock()
	for p := range w.watchedPaths {
		if p == cleanPath || strings.HasPrefix(p, prefix) {
			if w.watcher != nil {
				_ = w.watcher.Remove(p)
			}
			delete(w.watchedPaths, p)
		}
	}
}

func (w *watcherService) resolveLibraryID(eventPath string) (int64, bool) {
	cleanPath := filepath.Clean(eventPath)

	w.mu.Lock()
	defer w.mu.Unlock()

	if id, ok := w.watchedPaths[cleanPath]; ok {
		return id, true
	}
	dir := filepath.Dir(cleanPath)
	if id, ok := w.watchedPaths[dir]; ok {
		return id, true
	}

	var matchedID int64
	longest := -1
	for id, lib := range w.libraries {
		root := filepath.Clean(lib.DevicePath)
		if cleanPath == root || strings.HasPrefix(cleanPath, root+string(filepath.Separator)) {
			if len(root) > longest {
				longest = len(root)
				matchedID = id
			}
		}
	}
	if longest >= 0 {
		return matchedID, true
	}
	return 0, false
}

func (w *watcherService) scheduleDebouncedScan(libraryID int64) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.running {
		return
	}
	if existing, ok := w.timers[libraryID]; ok {
		existing.Stop()
	}

	delay := w.debounceDuration
	if delay <= 0 {
		delay = watcherDebounceDuration
	}

	w.timers[libraryID] = time.AfterFunc(delay, func() {
		w.triggerLibraryScan(libraryID)
	})
}

func (w *watcherService) triggerLibraryScan(libraryID int64) {
	w.mu.Lock()
	if !w.running || w.runCtx == nil || w.runCtx.Err() != nil {
		w.mu.Unlock()
		return
	}
	if w.scanning[libraryID] {
		// Reschedule slightly if a scan for this library is already running so changes aren't missed.
		if existing, ok := w.timers[libraryID]; ok {
			existing.Stop()
		}
		w.timers[libraryID] = time.AfterFunc(w.debounceDuration, func() {
			w.triggerLibraryScan(libraryID)
		})
		w.mu.Unlock()
		return
	}
	lib, ok := w.libraries[libraryID]
	if !ok || lib == nil || !lib.ScanEnabled {
		w.mu.Unlock()
		return
	}
	libCopy := *lib
	ctx := w.runCtx
	w.scanning[libraryID] = true
	w.wg.Add(1)
	w.mu.Unlock()

	defer func() {
		w.mu.Lock()
		delete(w.scanning, libraryID)
		w.mu.Unlock()
		w.wg.Done()
	}()

	if w.libRepo != nil {
		if fresh, err := w.libRepo.GetByID(ctx, libraryID); err == nil && fresh != nil {
			libCopy = *fresh
		}
	}
	if !libCopy.ScanEnabled {
		return
	}
	if w.scannerSvc != nil {
		if err := w.scannerSvc.ScanLibrary(ctx, &libCopy); err != nil && ctx.Err() == nil {
			log.Printf("[ERROR]: watcher scan failed for library %q: %v", libCopy.Name, err)
		}
	}
}

func (w *watcherService) scanAllEnabled(ctx context.Context) {
	if w.libRepo == nil || w.scannerSvc == nil {
		return
	}
	libs, err := w.libRepo.GetAll(ctx)
	if err != nil {
		log.Printf("[ERROR]: watcher periodic scan failed to list libraries: %v", err)
		return
	}
	for i := range libs {
		if ctx.Err() != nil {
			return
		}
		lib := libs[i]
		if !lib.ScanEnabled {
			continue
		}
		if err := w.scannerSvc.ScanLibrary(ctx, &lib); err != nil && ctx.Err() == nil {
			log.Printf("[ERROR]: periodic scan failed for library %q: %v", lib.Name, err)
		}
	}
}
