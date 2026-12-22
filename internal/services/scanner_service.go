package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/pkg/content"
	"github.com/siddhantmadhur/pequod/pkg/content/match"
	"github.com/siddhantmadhur/pequod/pkg/content/tmdb"
	"github.com/siddhantmadhur/pequod/pkg/transcoder"
)

const tmdbImageBaseURL = "https://image.tmdb.org/t/p/original"

var videoFileExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".m4v": true,
	".webm": true, ".ts": true, ".m2ts": true, ".mts": true, ".wmv": true,
	".flv": true, ".mpg": true, ".mpeg": true, ".vob": true, ".divx": true,
	".ogm": true, ".3gp": true,
}

var imageFileExtensions = []string{".jpg", ".jpeg", ".png", ".webp", ".gif"}

var ignoredSubdirs = map[string]bool{
	"extras":            true,
	"trailers":          true,
	"behind the scenes": true,
	"featurettes":       true,
	"deleted scenes":    true,
	"samples":           true,
	"interviews":        true,
}

type ScannerService interface {
	ScanLibrary(ctx context.Context, lib *domain.MediaLibrary) error
	ScanPath(ctx context.Context, lib *domain.MediaLibrary, path string) error
}

type scannerService struct {
	itemRepo       repository.MediaItemRepository
	streamRepo     repository.MediaStreamRepository
	artworkRepo    repository.ArtworkRepository
	libRepo        repository.LibraryRepository
	imageSvc       ImageService
	activitySvc    ActivityService
	metadataClient content.Client

	scanMu   sync.Mutex
	libLocks map[int64]*sync.Mutex
}

func NewScannerService(
	itemRepo repository.MediaItemRepository,
	streamRepo repository.MediaStreamRepository,
	artworkRepo repository.ArtworkRepository,
	libRepo repository.LibraryRepository,
	imageSvc ImageService,
	activitySvc ActivityService,
	metadataClient content.Client,
) ScannerService {
	if metadataClient == nil {
		metadataClient = tmdb.Client{ApiKey: os.Getenv("TMDB_READ_TOKEN")}
	}
	return &scannerService{
		itemRepo:       itemRepo,
		streamRepo:     streamRepo,
		artworkRepo:    artworkRepo,
		libRepo:        libRepo,
		imageSvc:       imageSvc,
		activitySvc:    activitySvc,
		metadataClient: metadataClient,
		libLocks:       make(map[int64]*sync.Mutex),
	}
}

func (s *scannerService) lockLibrary(libraryID int64) func() {
	s.scanMu.Lock()
	if s.libLocks == nil {
		s.libLocks = make(map[int64]*sync.Mutex)
	}
	mu, ok := s.libLocks[libraryID]
	if !ok {
		mu = &sync.Mutex{}
		s.libLocks[libraryID] = mu
	}
	s.scanMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

func (s *scannerService) client() content.Client {
	if s.metadataClient == nil {
		return tmdb.Client{ApiKey: os.Getenv("TMDB_READ_TOKEN")}
	}
	return s.metadataClient
}

func (s *scannerService) ScanLibrary(ctx context.Context, lib *domain.MediaLibrary) error {
	if lib == nil || strings.TrimSpace(lib.DevicePath) == "" {
		return domain.ErrInvalidInput
	}

	unlock := s.lockLibrary(lib.ID)
	defer unlock()

	rootInfo, err := os.Stat(lib.DevicePath)
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() {
		return fmt.Errorf("library path is not a directory: %s", lib.DevicePath)
	}

	s.logActivity(ctx, "library.scan.started", nil, fmt.Sprintf("Started scanning library %q", lib.Name), "info")

	var existingPaths []string
	var scanErr error

	switch lib.MediaType {
	case domain.LibraryTypeMovies:
		existingPaths, scanErr = s.scanMoviesLibrary(ctx, lib)
	case domain.LibraryTypeSeries:
		existingPaths, scanErr = s.scanSeriesLibrary(ctx, lib)
	default:
		return fmt.Errorf("unsupported library media type: %s", lib.MediaType)
	}

	if scanErr != nil {
		s.logActivity(ctx, "library.scan.failed", nil, fmt.Sprintf("Failed scanning library %q: %v", lib.Name, scanErr), "error")
		return scanErr
	}

	deletedFiles, err := s.itemRepo.DeleteByFilePathNotIn(ctx, lib.ID, existingPaths)
	if err != nil {
		return err
	}
	deletedContainers, err := s.itemRepo.DeleteEmptyContainers(ctx, lib.ID)
	if err != nil {
		return err
	}
	if err := s.libRepo.UpdateLastScanned(ctx, lib.ID, time.Now().UTC()); err != nil {
		return err
	}

	s.logActivity(
		ctx,
		"library.scan.completed",
		nil,
		fmt.Sprintf("Completed scanning library %q (%d items, %d removed)", lib.Name, len(existingPaths), deletedFiles+deletedContainers),
		"info",
	)
	return nil
}

func (s *scannerService) ScanPath(ctx context.Context, lib *domain.MediaLibrary, path string) error {
	if lib == nil || strings.TrimSpace(lib.DevicePath) == "" || strings.TrimSpace(path) == "" {
		return domain.ErrInvalidInput
	}

	unlock := s.lockLibrary(lib.ID)
	defer unlock()

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	cleanRoot := filepath.Clean(lib.DevicePath)
	cleanPath := filepath.Clean(path)

	switch lib.MediaType {
	case domain.LibraryTypeMovies:
		if info.IsDir() {
			videos, walkErr := collectVideos(cleanPath)
			if walkErr != nil {
				return walkErr
			}
			for _, vp := range videos {
				if err := s.scanMovieFile(ctx, lib, vp, cleanPath); err != nil {
					log.Printf("[ERROR]: failed to scan movie %s: %v", vp, err)
				}
			}
			return nil
		}
		if !isVideoFile(cleanPath) {
			return nil
		}
		movieDir := ""
		parent := filepath.Dir(cleanPath)
		if parent != cleanRoot {
			movieDir = parent
		}
		return s.scanMovieFile(ctx, lib, cleanPath, movieDir)

	case domain.LibraryTypeSeries:
		showDir, err := resolveShowDir(cleanRoot, cleanPath)
		if err != nil {
			return err
		}
		series, err := s.ensureSeries(ctx, lib, showDir, filepath.Base(showDir))
		if err != nil {
			return err
		}
		if info.IsDir() {
			videos, walkErr := collectVideos(cleanPath)
			if walkErr != nil {
				return walkErr
			}
			for _, vp := range videos {
				if err := s.scanEpisodeWithSeries(ctx, lib, series, vp); err != nil {
					log.Printf("[ERROR]: failed to scan episode %s: %v", vp, err)
				}
			}
			return nil
		}
		if !isVideoFile(cleanPath) {
			return nil
		}
		return s.scanEpisodeWithSeries(ctx, lib, series, cleanPath)

	default:
		return fmt.Errorf("unsupported library media type: %s", lib.MediaType)
	}
}

func (s *scannerService) scanMoviesLibrary(ctx context.Context, lib *domain.MediaLibrary) ([]string, error) {
	entries, err := os.ReadDir(lib.DevicePath)
	if err != nil {
		return nil, err
	}

	var existingPaths []string
	for _, entry := range entries {
		if ctx.Err() != nil {
			return existingPaths, ctx.Err()
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(lib.DevicePath, name)

		if !entry.IsDir() {
			if !isVideoFile(fullPath) || isTrailerFilename(name) {
				continue
			}
			if err := s.scanMovieFile(ctx, lib, fullPath, ""); err != nil {
				log.Printf("[ERROR]: failed to scan loose movie %s: %v", fullPath, err)
				continue
			}
			existingPaths = append(existingPaths, fullPath)
			continue
		}

		if ignoredSubdirs[strings.ToLower(name)] {
			continue
		}

		videos, err := collectVideos(fullPath)
		if err != nil {
			log.Printf("[ERROR]: failed to walk movie directory %s: %v", fullPath, err)
			continue
		}
		for _, vp := range videos {
			if err := s.scanMovieFile(ctx, lib, vp, fullPath); err != nil {
				log.Printf("[ERROR]: failed to scan movie %s: %v", vp, err)
				continue
			}
			existingPaths = append(existingPaths, vp)
		}
	}

	return existingPaths, nil
}

func (s *scannerService) scanMovieFile(ctx context.Context, lib *domain.MediaLibrary, videoPath string, movieDir string) error {
	existing, err := s.itemRepo.GetByFilePath(ctx, videoPath)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	parseInput := filepath.Base(videoPath)
	if movieDir != "" {
		parseInput = filepath.Join(filepath.Base(movieDir), filepath.Base(videoPath))
	}
	parsed := matcher.ParseMovie(parseInput)
	title := parsed.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	}

	item := &domain.MediaItem{
		LibraryID: lib.ID,
		MediaType: domain.MediaTypeMovie,
		Title:     title,
		SortTitle: title,
		Year:      parsed.Year,
		FilePath:  videoPath,
	}
	if existing != nil {
		item = existing
		item.MediaType = domain.MediaTypeMovie
		item.LibraryID = lib.ID
		item.FilePath = videoPath
		if item.Title == "" {
			item.Title = title
		}
		if item.SortTitle == "" {
			item.SortTitle = item.Title
		}
	}

	streams, probeErr := s.populateProbeData(item, videoPath)
	if probeErr != nil {
		log.Printf("[WARN]: ffprobe failed for %s: %v", videoPath, probeErr)
	}
	streams = appendSidecarSubtitles(streams, videoPath)

	var remoteArt []remoteArtworkSpec
	cl := s.client()
	if cl.IsEnabled() && item.TMDBID == nil {
		res, searchErr := cl.SearchMovies(content.SearchParam{
			Query: parsed.Title,
			Year:  int32(parsed.Year),
		})
		if searchErr == nil && len(res.Results) > 0 {
			best := res.Results[0]
			if details, detErr := cl.GetMovieDetails(best.Id); detErr == nil && details.Id != 0 {
				best = details
			}
			applyTMDBMovie(item, best)
			remoteArt = movieRemoteArt(best)
		}
	}

	saved, err := s.itemRepo.Upsert(ctx, item)
	if err != nil {
		return err
	}

	if err := s.streamRepo.ReplaceForItem(ctx, saved.ID, streams); err != nil {
		return err
	}

	s.syncMovieArtwork(ctx, saved.ID, videoPath, movieDir, remoteArt)
	return nil
}

func (s *scannerService) scanSeriesLibrary(ctx context.Context, lib *domain.MediaLibrary) ([]string, error) {
	entries, err := os.ReadDir(lib.DevicePath)
	if err != nil {
		return nil, err
	}

	var existingPaths []string
	for _, entry := range entries {
		if ctx.Err() != nil {
			return existingPaths, ctx.Err()
		}
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}

		showDir := filepath.Join(lib.DevicePath, entry.Name())
		series, err := s.ensureSeries(ctx, lib, showDir, entry.Name())
		if err != nil {
			log.Printf("[ERROR]: failed to index series %s: %v", showDir, err)
			continue
		}

		videos, err := collectVideos(showDir)
		if err != nil {
			log.Printf("[ERROR]: failed to walk series directory %s: %v", showDir, err)
			continue
		}

		for _, vp := range videos {
			if ctx.Err() != nil {
				return existingPaths, ctx.Err()
			}
			if err := s.scanEpisodeWithSeries(ctx, lib, series, vp); err != nil {
				log.Printf("[ERROR]: failed to scan episode %s: %v", vp, err)
				continue
			}
			existingPaths = append(existingPaths, vp)
		}
	}

	return existingPaths, nil
}

func (s *scannerService) ensureSeries(ctx context.Context, lib *domain.MediaLibrary, showDir, folderName string) (*domain.MediaItem, error) {
	existing, err := s.itemRepo.FindSeriesByPath(ctx, lib.ID, showDir)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	parsed := matcher.ParseMovie(folderName)
	title := parsed.Title
	if title == "" {
		title = folderName
	}

	series := &domain.MediaItem{
		LibraryID: lib.ID,
		MediaType: domain.MediaTypeSeries,
		Title:     title,
		SortTitle: title,
		Year:      parsed.Year,
		FilePath:  showDir,
	}
	if existing != nil {
		series = existing
		series.LibraryID = lib.ID
		series.MediaType = domain.MediaTypeSeries
		series.FilePath = showDir
		if series.Title == "" {
			series.Title = title
		}
		if series.SortTitle == "" {
			series.SortTitle = series.Title
		}
	}

	var remoteArt []remoteArtworkSpec
	cl := s.client()
	if cl.IsEnabled() && series.TMDBID == nil {
		res, searchErr := cl.SearchShows(content.SearchParam{
			Query: parsed.Title,
			Year:  int32(parsed.Year),
		})
		if searchErr == nil && len(res.Results) > 0 {
			best := res.Results[0]
			if details, detErr := cl.GetShowDetails(best.Id); detErr == nil && details.Id != 0 {
				best = details
			}
			applyTMDBShow(series, best)
			remoteArt = showRemoteArt(best)
		}
	}

	saved, err := s.itemRepo.Upsert(ctx, series)
	if err != nil {
		return nil, err
	}

	s.syncDirectoryArtwork(ctx, saved.ID, showDir, remoteArt)
	return saved, nil
}

func (s *scannerService) ensureSeason(ctx context.Context, lib *domain.MediaLibrary, series *domain.MediaItem, seasonNo int) (*domain.MediaItem, error) {
	existing, err := s.itemRepo.FindSeason(ctx, series.ID, seasonNo)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	seasonTitle := fmt.Sprintf("Season %d", seasonNo)
	if seasonNo == 0 {
		seasonTitle = "Specials"
	}

	season := &domain.MediaItem{
		LibraryID:    lib.ID,
		ParentID:     &series.ID,
		SeriesID:     &series.ID,
		MediaType:    domain.MediaTypeSeason,
		Title:        seasonTitle,
		SortTitle:    fmt.Sprintf("Season %04d", seasonNo),
		SeasonNumber: seasonNo,
		FilePath:     "", // Invariant: season rows MUST have empty/NULL file_path.
	}

	var remoteArt []remoteArtworkSpec
	cl := s.client()
	if cl.IsEnabled() && series.TMDBID != nil {
		details, detErr := cl.GetSeasonInformation(int(*series.TMDBID), seasonNo)
		if detErr == nil && (details.Id != 0 || details.Name != "") {
			if details.Name != "" {
				season.Title = details.Name
			}
			if details.Overview != "" {
				season.Overview = details.Overview
			}
			if details.AirDate != "" {
				season.PremiereDate = details.AirDate
				season.Year = parseYear(details.AirDate)
			}
			if details.Id != 0 {
				tmdbID := int64(details.Id)
				season.TMDBID = &tmdbID
			}
			if details.PosterPath != "" {
				remoteArt = append(remoteArt, remoteArtworkSpec{
					artworkType: domain.ArtworkTypePrimary,
					url:         tmdbImageURL(details.PosterPath),
				})
			}
		}
	}

	saved, err := s.itemRepo.Upsert(ctx, season)
	if err != nil {
		return nil, err
	}

	s.syncRemoteAndLocalSeasonArtwork(ctx, saved.ID, series.FilePath, seasonNo, remoteArt)
	return saved, nil
}

func (s *scannerService) scanEpisodeWithSeries(ctx context.Context, lib *domain.MediaLibrary, series *domain.MediaItem, videoPath string) error {
	relPath := videoPath
	if rel, err := filepath.Rel(lib.DevicePath, videoPath); err == nil {
		relPath = rel
	}

	seasonNo := 1
	episodeNo := 0
	if parsed, err := matcher.ParseShow(relPath); err == nil {
		seasonNo = parsed.SeasonNumber
		episodeNo = parsed.EpisodeNumber
	} else if sd, err2 := matcher.SeriesData(relPath); err2 == nil {
		seasonNo = sd.SeasonNumber
		episodeNo = sd.EpisodeNumber
	}

	season, err := s.ensureSeason(ctx, lib, series, seasonNo)
	if err != nil {
		return err
	}

	existing, err := s.itemRepo.GetByFilePath(ctx, videoPath)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	defaultTitle := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	if episodeNo > 0 {
		defaultTitle = fmt.Sprintf("S%02dE%02d", seasonNo, episodeNo)
	}

	ep := &domain.MediaItem{
		LibraryID:     lib.ID,
		ParentID:      &season.ID,
		SeriesID:      &series.ID,
		MediaType:     domain.MediaTypeEpisode,
		Title:         defaultTitle,
		SortTitle:     fmt.Sprintf("S%04dE%04d", seasonNo, episodeNo),
		SeasonNumber:  seasonNo,
		EpisodeNumber: episodeNo,
		FilePath:      videoPath,
	}
	if existing != nil {
		ep = existing
		ep.LibraryID = lib.ID
		ep.ParentID = &season.ID
		ep.SeriesID = &series.ID
		ep.MediaType = domain.MediaTypeEpisode
		ep.SeasonNumber = seasonNo
		ep.EpisodeNumber = episodeNo
		ep.FilePath = videoPath
		if ep.Title == "" {
			ep.Title = defaultTitle
		}
		if ep.SortTitle == "" {
			ep.SortTitle = fmt.Sprintf("S%04dE%04d", seasonNo, episodeNo)
		}
	}

	streams, probeErr := s.populateProbeData(ep, videoPath)
	if probeErr != nil {
		log.Printf("[WARN]: ffprobe failed for %s: %v", videoPath, probeErr)
	}
	streams = appendSidecarSubtitles(streams, videoPath)

	var remoteArt []remoteArtworkSpec
	cl := s.client()
	if cl.IsEnabled() && series.TMDBID != nil && episodeNo > 0 && ep.TMDBID == nil {
		epInfo, epErr := cl.GetEpisodeInformation(int(*series.TMDBID), seasonNo, episodeNo)
		if epErr == nil && (epInfo.Id != 0 || epInfo.Name != "") {
			if epInfo.Name != "" {
				ep.Title = epInfo.Name
			}
			if epInfo.Overview != "" {
				ep.Overview = epInfo.Overview
			}
			if epInfo.AirDate != "" {
				ep.PremiereDate = epInfo.AirDate
				ep.Year = parseYear(epInfo.AirDate)
			}
			if epInfo.VoteAverage > 0 {
				ep.CommunityRating = epInfo.VoteAverage
			}
			if epInfo.Runtime > 0 && ep.RuntimeTicks == 0 {
				ep.RuntimeTicks = int64(epInfo.Runtime) * 60 * 10_000_000
			}
			if epInfo.Id != 0 {
				tmdbID := int64(epInfo.Id)
				ep.TMDBID = &tmdbID
			}
			if epInfo.StillPath != "" {
				remoteArt = append(remoteArt, remoteArtworkSpec{
					artworkType: domain.ArtworkTypeThumb,
					url:         tmdbImageURL(epInfo.StillPath),
				})
			}
		}
	}

	saved, err := s.itemRepo.Upsert(ctx, ep)
	if err != nil {
		return err
	}

	if err := s.streamRepo.ReplaceForItem(ctx, saved.ID, streams); err != nil {
		return err
	}

	s.syncEpisodeArtwork(ctx, saved.ID, videoPath, remoteArt)
	return nil
}

func (s *scannerService) populateProbeData(item *domain.MediaItem, videoPath string) ([]domain.MediaStream, error) {
	if stat, err := os.Stat(videoPath); err == nil {
		item.FileSize = stat.Size()
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(videoPath)), ".")
	if ext != "" {
		item.Container = ext
	}

	probe, err := transcoder.FFprobe(videoPath)
	if err != nil {
		return nil, err
	}

	if dur := probe.Format.DurationSeconds(); dur > 0 {
		item.RuntimeTicks = int64(dur * 10_000_000)
	}
	if sz := probe.Format.SizeBytes(); sz > 0 {
		item.FileSize = sz
	}
	if br := probe.Format.BitRateInt(); br > 0 {
		item.Bitrate = br
	}
	if item.Container == "" && probe.Format.FormatName != "" {
		item.Container = strings.Split(probe.Format.FormatName, ",")[0]
	}

	streams := make([]domain.MediaStream, 0, len(probe.Streams))
	var videoCaptured, audioCaptured bool

	for _, st := range probe.Streams {
		var stType string
		switch strings.ToLower(st.CodecType) {
		case "video":
			stType = domain.StreamTypeVideo
			if !videoCaptured {
				item.VideoCodec = st.CodecName
				item.Width = st.Width
				item.Height = st.Height
				videoCaptured = true
			}
		case "audio":
			stType = domain.StreamTypeAudio
			if !audioCaptured {
				item.AudioCodec = st.CodecName
				audioCaptured = true
			}
		case "subtitle":
			stType = domain.StreamTypeSubtitle
		default:
			continue
		}

		streams = append(streams, domain.MediaStream{
			StreamIndex: st.Index,
			StreamType:  stType,
			Codec:       st.CodecName,
			Profile:     st.Profile,
			Language:    st.Language(),
			Title:       st.Title(),
			IsDefault:   st.IsDefault(),
			IsForced:    st.IsForced(),
			IsExternal:  false,
			Channels:    st.Channels,
			SampleRate:  st.SampleRateInt(),
			Bitrate:     st.BitRateInt(),
			Width:       st.Width,
			Height:      st.Height,
			PixelFormat: st.PixFmt,
		})
	}

	return streams, nil
}

func appendSidecarSubtitles(streams []domain.MediaStream, videoPath string) []domain.MediaStream {
	subs, err := transcoder.FindSidecarSubtitles(videoPath)
	if err != nil || len(subs) == 0 {
		return streams
	}

	sort.Slice(subs, func(i, j int) bool {
		return subs[i].FilePath < subs[j].FilePath
	})

	nextIdx := 0
	for _, st := range streams {
		if st.StreamIndex >= nextIdx {
			nextIdx = st.StreamIndex + 1
		}
	}

	for _, sub := range subs {
		title := sub.Title
		if title == "" && sub.Language != "" {
			title = strings.ToUpper(sub.Language)
		}
		if sub.IsSDH && title != "" && !strings.Contains(strings.ToLower(title), "sdh") {
			title += " (SDH)"
		}
		streams = append(streams, domain.MediaStream{
			StreamIndex:  nextIdx,
			StreamType:   domain.StreamTypeSubtitle,
			Codec:        sub.Format,
			Language:     sub.Language,
			Title:        title,
			IsDefault:    sub.IsDefault,
			IsForced:     sub.IsForced,
			IsExternal:   true,
			ExternalPath: sub.FilePath,
		})
		nextIdx++
	}
	return streams
}

type remoteArtworkSpec struct {
	artworkType string
	url         string
}

func (s *scannerService) syncMovieArtwork(ctx context.Context, itemID int64, videoPath, movieDir string, remoteArt []remoteArtworkSpec) {
	if s.imageSvc == nil {
		return
	}

	for _, r := range remoteArt {
		if r.url != "" {
			_, _ = s.imageSvc.CacheRemoteArtwork(ctx, itemID, r.artworkType, r.url)
		}
	}

	if movieDir != "" {
		s.indexFolderArtwork(ctx, itemID, movieDir)
	}
	s.indexStemArtwork(ctx, itemID, videoPath)

	s.ensureFallbackThumbnail(ctx, itemID, videoPath)
}

func (s *scannerService) syncDirectoryArtwork(ctx context.Context, itemID int64, dirPath string, remoteArt []remoteArtworkSpec) {
	if s.imageSvc == nil {
		return
	}
	for _, r := range remoteArt {
		if r.url != "" {
			_, _ = s.imageSvc.CacheRemoteArtwork(ctx, itemID, r.artworkType, r.url)
		}
	}
	if dirPath != "" {
		s.indexFolderArtwork(ctx, itemID, dirPath)
	}
}

func (s *scannerService) syncRemoteAndLocalSeasonArtwork(ctx context.Context, itemID int64, showDir string, seasonNo int, remoteArt []remoteArtworkSpec) {
	if s.imageSvc == nil {
		return
	}
	for _, r := range remoteArt {
		if r.url != "" {
			_, _ = s.imageSvc.CacheRemoteArtwork(ctx, itemID, r.artworkType, r.url)
		}
	}
	if showDir == "" {
		return
	}

	var candidates []string
	if seasonNo == 0 {
		candidates = append(candidates, "season-specials-poster")
	} else {
		candidates = append(candidates,
			fmt.Sprintf("season%02d-poster", seasonNo),
			fmt.Sprintf("season%d-poster", seasonNo),
		)
	}
	for _, base := range candidates {
		if p := findFirstImage(showDir, base); p != "" {
			_, _ = s.imageSvc.IndexLocalArtwork(ctx, itemID, domain.ArtworkTypePrimary, p)
			return
		}
	}

	// Also check Season subfolder (e.g., Season 1/poster.jpg or Season 01/poster.jpg)
	for _, subDir := range []string{
		fmt.Sprintf("Season %d", seasonNo),
		fmt.Sprintf("Season %02d", seasonNo),
		fmt.Sprintf("season %d", seasonNo),
		fmt.Sprintf("S%02d", seasonNo),
	} {
		full := filepath.Join(showDir, subDir)
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			s.indexFolderArtwork(ctx, itemID, full)
			return
		}
	}
}

func (s *scannerService) syncEpisodeArtwork(ctx context.Context, itemID int64, videoPath string, remoteArt []remoteArtworkSpec) {
	if s.imageSvc == nil {
		return
	}
	for _, r := range remoteArt {
		if r.url != "" {
			_, _ = s.imageSvc.CacheRemoteArtwork(ctx, itemID, r.artworkType, r.url)
		}
	}
	s.indexStemArtwork(ctx, itemID, videoPath)
	s.ensureFallbackThumbnail(ctx, itemID, videoPath)
}

func (s *scannerService) indexFolderArtwork(ctx context.Context, itemID int64, dir string) {
	mappings := []struct {
		names   []string
		artType string
	}{
		{[]string{"poster", "folder", "cover"}, domain.ArtworkTypePrimary},
		{[]string{"backdrop", "fanart"}, domain.ArtworkTypeBackdrop},
		{[]string{"thumb", "landscape"}, domain.ArtworkTypeThumb},
		{[]string{"logo", "clearlogo"}, domain.ArtworkTypeLogo},
		{[]string{"banner"}, domain.ArtworkTypeBanner},
	}

	for _, m := range mappings {
		for _, base := range m.names {
			if p := findFirstImage(dir, base); p != "" {
				_, _ = s.imageSvc.IndexLocalArtwork(ctx, itemID, m.artType, p)
				break
			}
		}
	}
}

func (s *scannerService) indexStemArtwork(ctx context.Context, itemID int64, videoPath string) {
	dir := filepath.Dir(videoPath)
	stem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	if stem == "" {
		return
	}

	mappings := []struct {
		suffixes []string
		artType  string
	}{
		{[]string{"-poster", ""}, domain.ArtworkTypePrimary},
		{[]string{"-backdrop", "-fanart"}, domain.ArtworkTypeBackdrop},
		{[]string{"-thumb"}, domain.ArtworkTypeThumb},
		{[]string{"-logo", "-clearlogo"}, domain.ArtworkTypeLogo},
		{[]string{"-banner"}, domain.ArtworkTypeBanner},
	}

	for _, m := range mappings {
		for _, suf := range m.suffixes {
			if p := findFirstImage(dir, stem+suf); p != "" {
				_, _ = s.imageSvc.IndexLocalArtwork(ctx, itemID, m.artType, p)
				break
			}
		}
	}
}

func (s *scannerService) ensureFallbackThumbnail(ctx context.Context, itemID int64, videoPath string) {
	if s.artworkRepo != nil {
		arts, err := s.artworkRepo.GetByItemID(ctx, itemID)
		if err == nil {
			for _, a := range arts {
				if a.ArtworkType == domain.ArtworkTypePrimary || a.ArtworkType == domain.ArtworkTypeThumb {
					return
				}
			}
		}
	}
	_, _ = s.imageSvc.GenerateVideoThumbnail(ctx, itemID, videoPath)
}

func findFirstImage(dir, baseName string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	targets := make(map[string]bool, len(imageFileExtensions))
	for _, ext := range imageFileExtensions {
		targets[strings.ToLower(baseName+ext)] = true
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if targets[strings.ToLower(e.Name())] {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

func (s *scannerService) logActivity(ctx context.Context, eventType string, itemID *int64, message, severity string) {
	if s.activitySvc == nil {
		return
	}
	s.activitySvc.Log(ctx, nil, eventType, itemID, message, severity, "")
}

func collectVideos(root string) ([]string, error) {
	var videos []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && ignoredSubdirs[strings.ToLower(name)] {
				return filepath.SkipDir
			}
			return nil
		}
		if isVideoFile(path) && !isTrailerFilename(name) {
			videos = append(videos, path)
		}
		return nil
	})
	sort.Strings(videos)
	return videos, err
}

func resolveShowDir(libRoot, targetPath string) (string, error) {
	rel, err := filepath.Rel(libRoot, targetPath)
	if err != nil || strings.HasPrefix(rel, "..") || rel == "." {
		return "", domain.ErrInvalidInput
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) == 0 || parts[0] == "" {
		return "", domain.ErrInvalidInput
	}
	return filepath.Join(libRoot, parts[0]), nil
}

func isVideoFile(path string) bool {
	return videoFileExtensions[strings.ToLower(filepath.Ext(path))]
}

func isTrailerFilename(name string) bool {
	stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	return strings.HasSuffix(stem, "-trailer")
}

func tmdbImageURL(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return tmdbImageBaseURL + path
}

func movieRemoteArt(m content.Movie) []remoteArtworkSpec {
	var specs []remoteArtworkSpec
	if m.PosterPath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypePrimary, tmdbImageURL(m.PosterPath)})
	}
	if m.BackdropPath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypeBackdrop, tmdbImageURL(m.BackdropPath)})
	}
	if len(m.Images.Logos) > 0 && m.Images.Logos[0].FilePath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypeLogo, tmdbImageURL(m.Images.Logos[0].FilePath)})
	}
	return specs
}

func showRemoteArt(sh content.Show) []remoteArtworkSpec {
	var specs []remoteArtworkSpec
	if sh.PosterPath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypePrimary, tmdbImageURL(sh.PosterPath)})
	}
	if sh.BackdropPath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypeBackdrop, tmdbImageURL(sh.BackdropPath)})
	}
	if len(sh.Images.Logos) > 0 && sh.Images.Logos[0].FilePath != "" {
		specs = append(specs, remoteArtworkSpec{domain.ArtworkTypeLogo, tmdbImageURL(sh.Images.Logos[0].FilePath)})
	}
	return specs
}

func applyTMDBMovie(item *domain.MediaItem, m content.Movie) {
	if m.Title != "" {
		item.Title = m.Title
		item.SortTitle = m.Title
	}
	if m.OriginalTitle != "" {
		item.OriginalTitle = m.OriginalTitle
	}
	if m.Overview != "" {
		item.Overview = m.Overview
	}
	if m.Tagline != "" {
		item.Tagline = m.Tagline
	}
	if m.ReleaseDate != "" {
		item.PremiereDate = m.ReleaseDate
		if y := parseYear(m.ReleaseDate); y > 0 {
			item.Year = y
		}
	}
	if m.VoteAverage > 0 {
		item.CommunityRating = m.VoteAverage
	}
	if m.Runtime > 0 && item.RuntimeTicks == 0 {
		item.RuntimeTicks = int64(m.Runtime) * 60 * 10_000_000
	}
	if m.Id != 0 {
		tmdbID := int64(m.Id)
		item.TMDBID = &tmdbID
	}
	if m.ImdbId != "" {
		item.IMDBID = m.ImdbId
	}
	if len(m.Genres) > 0 {
		genres := make([]string, 0, len(m.Genres))
		for _, g := range m.Genres {
			if g.Name != "" {
				genres = append(genres, g.Name)
			}
		}
		item.Genres = genres
	}
	if len(m.ProductionCompanies) > 0 {
		studios := make([]string, 0, len(m.ProductionCompanies))
		for _, c := range m.ProductionCompanies {
			if c.Name != "" {
				studios = append(studios, c.Name)
			}
		}
		item.Studios = studios
	}
	if cert := extractMovieCertification(m.ReleaseDates); cert != "" {
		item.OfficialRating = cert
	}
	if people := extractCreditsPeople(m.Credits); len(people) > 0 {
		item.People = people
	}
}

func applyTMDBShow(item *domain.MediaItem, sh content.Show) {
	if sh.Name != "" {
		item.Title = sh.Name
		item.SortTitle = sh.Name
	}
	if sh.OriginalName != "" {
		item.OriginalTitle = sh.OriginalName
	}
	if sh.Overview != "" {
		item.Overview = sh.Overview
	}
	if sh.FirstAirDate != "" {
		item.PremiereDate = sh.FirstAirDate
		if y := parseYear(sh.FirstAirDate); y > 0 {
			item.Year = y
		}
	}
	if sh.VoteAverage > 0 {
		item.CommunityRating = sh.VoteAverage
	}
	if sh.Id != 0 {
		tmdbID := int64(sh.Id)
		item.TMDBID = &tmdbID
	}
	if len(sh.Genres) > 0 {
		genres := make([]string, 0, len(sh.Genres))
		for _, g := range sh.Genres {
			if g.Name != "" {
				genres = append(genres, g.Name)
			}
		}
		item.Genres = genres
	}
	if len(sh.ProductionCompanies) > 0 {
		studios := make([]string, 0, len(sh.ProductionCompanies))
		for _, c := range sh.ProductionCompanies {
			if c.Name != "" {
				studios = append(studios, c.Name)
			}
		}
		item.Studios = studios
	}
	if cert := extractShowCertification(sh.ContentRatings); cert != "" {
		item.OfficialRating = cert
	}
	if people := extractCreditsPeople(sh.Credits); len(people) > 0 {
		item.People = people
	}
}

func extractMovieCertification(rd content.ReleaseDatesResponse) string {
	for _, country := range rd.Results {
		if strings.EqualFold(country.Iso31661, "US") {
			for _, entry := range country.ReleaseDates {
				if entry.Certification != "" {
					return entry.Certification
				}
			}
		}
	}
	for _, country := range rd.Results {
		for _, entry := range country.ReleaseDates {
			if entry.Certification != "" {
				return entry.Certification
			}
		}
	}
	return ""
}

func extractShowCertification(cr content.ContentRatingsResponse) string {
	for _, entry := range cr.Results {
		if strings.EqualFold(entry.Iso31661, "US") && entry.Rating != "" {
			return entry.Rating
		}
	}
	for _, entry := range cr.Results {
		if entry.Rating != "" {
			return entry.Rating
		}
	}
	return ""
}

func extractCreditsPeople(credits content.Credits) []domain.Person {
	var people []domain.Person
	for i, c := range credits.Cast {
		if i >= 20 {
			break
		}
		if c.Name != "" {
			people = append(people, domain.Person{
				Name: c.Name,
				Role: c.Character,
				Type: "Actor",
			})
		}
	}
	for _, c := range credits.Crew {
		if c.Name == "" {
			continue
		}
		switch strings.ToLower(c.Job) {
		case "director":
			people = append(people, domain.Person{Name: c.Name, Role: c.Job, Type: "Director"})
		case "writer", "screenplay", "story":
			people = append(people, domain.Person{Name: c.Name, Role: c.Job, Type: "Writer"})
		}
	}
	return people
}

func parseYear(dateStr string) int {
	if len(dateStr) < 4 {
		return 0
	}
	y, err := strconv.Atoi(dateStr[:4])
	if err != nil {
		return 0
	}
	return y
}
