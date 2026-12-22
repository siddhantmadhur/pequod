package services

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/siddhantmadhur/pequod/internal/config"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/pkg/transcoder"
)

type PlaybackRequest struct {
	ItemID              int64
	Preset              string
	PlaybackSeconds     int64
	DirectPlay          *bool
	PlayMethod          string // optional explicit override: "DirectPlay" | "Remux" | "Transcode"
	MaxBitrate          int64
	MaxWidth            int
	MaxHeight           int
	AudioStreamIndex    *int
	SubtitleStreamIndex *int
	SupportedContainers []string
	SupportedVideo      []string
	SupportedAudio      []string
	DeviceID            string
	ClientName          string
	DeviceName          string
}

type MediaService interface {
	StartReaper(ctx context.Context)
	StopAllSessions()
	GetPlaybackInfo(ctx context.Context, user *domain.User, req PlaybackRequest) (*domain.PlaybackInfoResponse, error)
	GetMasterPlaylist(sessionID string, segmentURLTemplate string) (string, error)
	GetStreamFile(sessionID string, segmentNo int64) (string, error)
	GetDirectPlayFilePath(ctx context.Context, user *domain.User, mediaID int64) (string, error)
	GetSubtitleContent(ctx context.Context, user *domain.User, mediaID int64, streamIndex int, targetFormat string) ([]byte, string, error)
	CheckSessionAccess(sessionID string, user *domain.User, itemID int64) error
	StopSession(sessionID string) error
	StopUserSession(sessionID string, user *domain.User) error
	StopDeviceSessions(userID int64, deviceID string)
	GetAllSessions() []domain.StreamingSessionInfo
}

type sessionRecord struct {
	session   *transcoder.FfmpegSession
	historyID int64
	userID    int64
	username  string
	startedAt time.Time
}

type mediaService struct {
	itemRepo    repository.MediaItemRepository
	streamRepo  repository.MediaStreamRepository
	userRepo    repository.UserRepository
	activitySvc ActivityService
	cfg         *config.Config

	sessions map[string]*sessionRecord
	mu       sync.RWMutex
}

func NewMediaService(
	itemRepo repository.MediaItemRepository,
	streamRepo repository.MediaStreamRepository,
	userRepo repository.UserRepository,
	activitySvc ActivityService,
	cfg *config.Config,
) MediaService {
	if cfg == nil {
		cfg = &config.Config{}
		cfg.ApplyDefaults()
	}
	return &mediaService{
		itemRepo:    itemRepo,
		streamRepo:  streamRepo,
		userRepo:    userRepo,
		activitySvc: activitySvc,
		cfg:         cfg,
		sessions:    make(map[string]*sessionRecord),
	}
}

func (s *mediaService) StartReaper(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	idleMinutes := 10
	if s.cfg != nil && s.cfg.Transcoding.IdleTimeoutMinutes > 0 {
		idleMinutes = s.cfg.Transcoding.IdleTimeoutMinutes
	}
	maxIdle := time.Duration(idleMinutes) * time.Minute

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.ReapIdleSessions(maxIdle)
		}
	}
}

func (s *mediaService) ReapIdleSessions(maxIdle time.Duration) int {
	if maxIdle <= 0 {
		return 0
	}

	var toDestroy []*sessionRecord
	s.mu.Lock()
	for id, rec := range s.sessions {
		if rec == nil || rec.session == nil {
			delete(s.sessions, id)
			continue
		}
		if time.Since(rec.session.LastAccessed()) > maxIdle {
			toDestroy = append(toDestroy, rec)
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()

	for _, rec := range toDestroy {
		s.finalizeRecord(rec)
	}
	return len(toDestroy)
}

func (s *mediaService) StopAllSessions() {
	s.mu.Lock()
	records := make([]*sessionRecord, 0, len(s.sessions))
	for id, rec := range s.sessions {
		if rec != nil {
			records = append(records, rec)
		}
		delete(s.sessions, id)
	}
	s.mu.Unlock()

	for _, rec := range records {
		s.finalizeRecord(rec)
	}
}

func (s *mediaService) CheckSessionAccess(sessionID string, user *domain.User, itemID int64) error {
	s.mu.RLock()
	rec, exists := s.sessions[sessionID]
	s.mu.RUnlock()

	if !exists || rec == nil || rec.session == nil {
		return domain.ErrSessionNotFound
	}
	if user != nil && !user.IsAdmin() && rec.userID != user.ID {
		return domain.ErrForbidden
	}
	if itemID > 0 && rec.session.MediaID != itemID {
		return domain.ErrForbidden
	}
	return nil
}

func (s *mediaService) StopSession(sessionID string) error {
	s.mu.Lock()
	rec, exists := s.sessions[sessionID]
	if exists {
		delete(s.sessions, sessionID)
	}
	s.mu.Unlock()

	if !exists || rec == nil {
		return domain.ErrSessionNotFound
	}
	s.finalizeRecord(rec)
	return nil
}

func (s *mediaService) StopUserSession(sessionID string, user *domain.User) error {
	s.mu.Lock()
	rec, exists := s.sessions[sessionID]
	if !exists || rec == nil {
		s.mu.Unlock()
		return domain.ErrSessionNotFound
	}
	if user == nil || (!user.IsAdmin() && rec.userID != user.ID) {
		s.mu.Unlock()
		return domain.ErrForbidden
	}
	delete(s.sessions, sessionID)
	s.mu.Unlock()

	s.finalizeRecord(rec)
	return nil
}

func (s *mediaService) StopDeviceSessions(userID int64, deviceID string) {
	if deviceID == "" {
		return
	}

	var toDestroy []*sessionRecord
	s.mu.Lock()
	for id, rec := range s.sessions {
		if rec != nil && rec.session != nil && rec.userID == userID && rec.session.DeviceID == deviceID {
			toDestroy = append(toDestroy, rec)
			delete(s.sessions, id)
		}
	}
	s.mu.Unlock()

	for _, rec := range toDestroy {
		s.finalizeRecord(rec)
	}
}

func (s *mediaService) finalizeRecord(rec *sessionRecord) {
	if rec == nil {
		return
	}
	if rec.session != nil {
		_ = rec.session.Destroy()
	}
	if s.activitySvc != nil && rec.historyID > 0 {
		now := time.Now().UTC()
		dur := int64(now.Sub(rec.startedAt).Seconds())
		if dur < 0 {
			dur = 0
		}
		_ = s.activitySvc.StopPlayback(context.Background(), rec.historyID, dur)
	}
}

func (s *mediaService) checkItemAccess(ctx context.Context, user *domain.User, item *domain.MediaItem) error {
	if user == nil || user.IsAdmin() || user.Permissions.AllLibraries {
		return nil
	}
	if s.userRepo == nil {
		return domain.ErrForbidden
	}
	allowed, err := s.userRepo.GetLibraryAccess(ctx, user.ID)
	if err != nil {
		return err
	}
	if !slices.Contains(allowed, item.LibraryID) {
		return domain.ErrForbidden
	}
	return nil
}

func (s *mediaService) GetPlaybackInfo(ctx context.Context, user *domain.User, req PlaybackRequest) (*domain.PlaybackInfoResponse, error) {
	if req.PlaybackSeconds < 0 {
		req.PlaybackSeconds = 0
	}

	item, err := s.itemRepo.GetByID(ctx, req.ItemID)
	if err != nil {
		return nil, err
	}
	if err := s.checkItemAccess(ctx, user, item); err != nil {
		return nil, err
	}
	if strings.TrimSpace(item.FilePath) == "" {
		return nil, domain.ErrInvalidInput
	}

	var streams []domain.MediaStream
	if s.streamRepo != nil {
		if st, stErr := s.streamRepo.GetByItemID(ctx, item.ID); stErr == nil {
			streams = st
		}
	}

	// Check image-based subtitle burn-in requirement.
	var burnInIdx *int
	var burnInCodec string
	forceTranscode := false
	if req.SubtitleStreamIndex != nil {
		for _, st := range streams {
			if st.StreamType == domain.StreamTypeSubtitle && st.StreamIndex == *req.SubtitleStreamIndex {
				if !st.IsExternal && transcoder.IsImageSubtitleCodec(st.Codec) {
					idx := st.StreamIndex
					burnInIdx = &idx
					burnInCodec = st.Codec
					forceTranscode = true
				}
				break
			}
		}
	}

	// Compute effective bitrate cap from request and user permission.
	effectiveMaxBitrate := req.MaxBitrate
	if user != nil && user.Permissions.MaxBitrate > 0 {
		if effectiveMaxBitrate <= 0 || user.Permissions.MaxBitrate < effectiveMaxBitrate {
			effectiveMaxBitrate = user.Permissions.MaxBitrate
		}
	}

	if (effectiveMaxBitrate > 0 && item.Bitrate > effectiveMaxBitrate) ||
		(req.MaxWidth > 0 && item.Width > req.MaxWidth) ||
		(req.MaxHeight > 0 && item.Height > req.MaxHeight) {
		forceTranscode = true
	}

	selectedAudioCodec := resolveSelectedAudioCodec(item, streams, req.AudioStreamIndex)
	remuxAudioCodec := "copy"

	var playMethod string
	switch {
	case forceTranscode:
		playMethod = transcoder.PlayMethodTranscode

	case strings.TrimSpace(req.PlayMethod) != "":
		switch strings.ToLower(strings.TrimSpace(req.PlayMethod)) {
		case "directplay", "direct_play", "direct":
			playMethod = transcoder.PlayMethodDirectPlay
		case "remux":
			playMethod = transcoder.PlayMethodRemux
		case "transcode":
			playMethod = transcoder.PlayMethodTranscode
		default:
			return nil, domain.ErrInvalidInput
		}

	case req.DirectPlay != nil:
		if *req.DirectPlay {
			playMethod = transcoder.PlayMethodDirectPlay
		} else {
			playMethod = transcoder.PlayMethodTranscode
		}

	default:
		containerOK := len(req.SupportedContainers) == 0 || containerMatches(item.Container, req.SupportedContainers)
		videoOK := len(req.SupportedVideo) == 0 || codecMatches(item.VideoCodec, req.SupportedVideo)
		audioOK := len(req.SupportedAudio) == 0 || selectedAudioCodec == "" || codecMatches(selectedAudioCodec, req.SupportedAudio)

		switch {
		case containerOK && videoOK && audioOK:
			playMethod = transcoder.PlayMethodDirectPlay
		case videoOK:
			playMethod = transcoder.PlayMethodRemux
			if !audioOK {
				remuxAudioCodec = "aac"
			}
		default:
			playMethod = transcoder.PlayMethodTranscode
		}
	}

	// Enforce user playback permissions.
	if user != nil {
		if playMethod == transcoder.PlayMethodDirectPlay && !user.Permissions.AllowDirectPlay {
			if (req.DirectPlay != nil && *req.DirectPlay) || strings.EqualFold(req.PlayMethod, transcoder.PlayMethodDirectPlay) {
				return nil, domain.ErrForbidden
			}
			if !user.Permissions.AllowTranscoding {
				return nil, domain.ErrTranscodingForbidden
			}
			playMethod = transcoder.PlayMethodTranscode
		}

		if playMethod == transcoder.PlayMethodTranscode && !user.Permissions.AllowTranscoding {
			return nil, domain.ErrTranscodingForbidden
		}

		if playMethod == transcoder.PlayMethodRemux && remuxAudioCodec != "copy" && !user.Permissions.AllowTranscoding {
			return nil, domain.ErrTranscodingForbidden
		}
	}

	var userIDVal int64
	var userIDStr string
	var username string
	if user != nil {
		userIDVal = user.ID
		userIDStr = fmt.Sprint(user.ID)
		username = user.Username
	}

	if playMethod == transcoder.PlayMethodDirectPlay {
		if s.activitySvc != nil && user != nil {
			s.activitySvc.Log(ctx, &user.ID, "playback.direct_play", &item.ID, fmt.Sprintf("%s started direct play of %q", user.Username, item.Title), "info", "")
		}
		directURL := fmt.Sprintf("/api/v1/media/%d/direct/stream", item.ID)
		return &domain.PlaybackInfoResponse{
			MediaID:         fmt.Sprint(item.ID),
			MediaUUID:       item.UUID,
			PlayMethod:      transcoder.PlayMethodDirectPlay,
			StreamURL:       directURL,
			DirectStreamURL: directURL,
			UserID:          userIDStr,
			Container:       item.Container,
			RuntimeTicks:    item.RuntimeTicks,
			Streams:         streams,
		}, nil
	}

	lengthOfFile, err := transcoder.GetLengthOfFile(item.FilePath)
	if err != nil {
		if item.RuntimeTicks > 0 {
			lengthOfFile = float64(item.RuntimeTicks) / 10_000_000
		} else {
			return nil, fmt.Errorf("failed to get file duration: %w", err)
		}
	}

	preset := strings.TrimSpace(req.Preset)
	if preset == "" && s.cfg != nil {
		preset = s.cfg.Transcoding.DefaultPreset
	}
	if preset == "" {
		preset = "veryfast"
	}

	hwAccel := "none"
	hwDevice := ""
	if s.cfg != nil && s.cfg.Transcoding.HWAccel != "" {
		hwAccel = s.cfg.Transcoding.HWAccel
		hwDevice = s.cfg.Transcoding.HWDevice
	}

	opts := transcoder.TranscodeOptions{
		PlayMethod:          playMethod,
		MaxBitrate:          effectiveMaxBitrate,
		MaxWidth:            req.MaxWidth,
		MaxHeight:           req.MaxHeight,
		VideoCodec:          "h264",
		AudioCodec:          "aac",
		AudioStreamIndex:    req.AudioStreamIndex,
		SubtitleBurnInIndex: burnInIdx,
		SubtitleBurnInCodec: burnInCodec,
		HWAccel:             hwAccel,
		HWDevice:            hwDevice,
		Preset:              preset,
		SegmentDuration:     2,
	}
	if playMethod == transcoder.PlayMethodRemux {
		opts.AudioCodec = remuxAudioCodec
	}

	session, err := transcoder.NewFfmpegSessionWithOptions(item.FilePath, req.PlaybackSeconds, s.cfg.CacheDir, item.ID, opts)
	if err != nil {
		return nil, err
	}

	session.UserID = userIDVal
	session.MediaUUID = item.UUID
	session.DeviceID = req.DeviceID
	session.ClientName = req.ClientName
	session.StopPlaybackSecond = int64(math.Ceil(lengthOfFile))
	if session.StopPlaybackSecond <= 0 {
		session.StopPlaybackSecond = 2
	}
	session.SegmentBuffer = transcoder.NewSegment(session.CurrentPlaybackSecond/2, session.StopPlaybackSecond/2)

	now := time.Now().UTC()
	rec := &sessionRecord{
		session:   session,
		userID:    userIDVal,
		username:  username,
		startedAt: now,
	}

	go session.Start()
	if !session.WaitForSegment(req.PlaybackSeconds/2, 10*time.Second) {
		_ = session.Destroy()
		return nil, fmt.Errorf("timeout waiting for initial transcode segment")
	}

	if s.activitySvc != nil && user != nil {
		if histID, histErr := s.activitySvc.StartPlayback(ctx, user.ID, item.ID, req.ClientName, req.DeviceName, playMethod); histErr == nil {
			rec.historyID = histID
		}
	}

	s.mu.Lock()
	s.sessions[session.ID] = rec
	s.mu.Unlock()

	return &domain.PlaybackInfoResponse{
		SessionID:       session.ID,
		MediaID:         fmt.Sprint(item.ID),
		MediaUUID:       item.UUID,
		PlayMethod:      playMethod,
		Preset:          session.Preset,
		StreamURL:       session.StreamURL,
		DirectStreamURL: fmt.Sprintf("/api/v1/media/%d/direct/stream", item.ID),
		UserID:          userIDStr,
		Container:       "hls",
		RuntimeTicks:    item.RuntimeTicks,
		Streams:         streams,
	}, nil
}

func (s *mediaService) GetMasterPlaylist(sessionID string, segmentURLTemplate string) (string, error) {
	s.mu.RLock()
	rec, exists := s.sessions[sessionID]
	s.mu.RUnlock()

	if !exists || rec == nil || rec.session == nil {
		return "", domain.ErrSessionNotFound
	}

	rec.session.Touch()
	if strings.TrimSpace(segmentURLTemplate) == "" {
		return transcoder.CreatePlaylistHLSFile(rec.session.MediaID, rec.session.ID, rec.session.CurrentPath, "", "")
	}
	return transcoder.CreatePlaylistHLSFileWithTemplate(rec.session.CurrentPath, segmentURLTemplate, rec.session.Options.SegmentDuration)
}

func (s *mediaService) GetStreamFile(sessionID string, segmentNo int64) (string, error) {
	s.mu.RLock()
	rec, exists := s.sessions[sessionID]
	s.mu.RUnlock()

	if !exists || rec == nil || rec.session == nil {
		return "", domain.ErrSessionNotFound
	}

	session := rec.session
	session.Touch()

	if !session.DoesSegmentExist(segmentNo) {
		if err := session.SkipTo(segmentNo); err != nil {
			return "", err
		}
	}
	if !session.WaitForSegment(segmentNo, 10*time.Second) {
		return "", domain.ErrNotFound
	}
	session.Touch()

	return filepath.Join(session.TranscodePath, fmt.Sprintf("master%d.ts", segmentNo)), nil
}

func (s *mediaService) GetDirectPlayFilePath(ctx context.Context, user *domain.User, mediaID int64) (string, error) {
	item, err := s.itemRepo.GetByID(ctx, mediaID)
	if err != nil {
		return "", err
	}
	if err := s.checkItemAccess(ctx, user, item); err != nil {
		return "", err
	}
	if user != nil && !user.Permissions.AllowDirectPlay {
		return "", domain.ErrForbidden
	}
	if strings.TrimSpace(item.FilePath) == "" {
		return "", domain.ErrNotFound
	}
	return item.FilePath, nil
}

func (s *mediaService) GetSubtitleContent(ctx context.Context, user *domain.User, mediaID int64, streamIndex int, targetFormat string) ([]byte, string, error) {
	item, err := s.itemRepo.GetByID(ctx, mediaID)
	if err != nil {
		return nil, "", err
	}
	if err := s.checkItemAccess(ctx, user, item); err != nil {
		return nil, "", err
	}

	stream, err := s.streamRepo.GetByItemAndIndex(ctx, mediaID, streamIndex)
	if err != nil {
		return nil, "", err
	}
	if stream.StreamType != domain.StreamTypeSubtitle {
		return nil, "", domain.ErrInvalidInput
	}
	if !stream.IsExternal && transcoder.IsImageSubtitleCodec(stream.Codec) {
		return nil, "", domain.ErrInvalidInput
	}

	if strings.TrimSpace(targetFormat) == "" {
		targetFormat = "vtt"
	}
	ct := subtitleContentType(targetFormat)
	if ct == "" {
		return nil, "", domain.ErrInvalidInput
	}

	var data []byte
	if stream.IsExternal {
		data, err = transcoder.ConvertSubtitleFile(stream.ExternalPath, targetFormat)
	} else {
		data, err = transcoder.ExtractEmbeddedSubtitle(item.FilePath, stream.StreamIndex, targetFormat)
	}
	if err != nil {
		return nil, "", err
	}
	return data, ct, nil
}

func (s *mediaService) GetAllSessions() []domain.StreamingSessionInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]domain.StreamingSessionInfo, 0, len(s.sessions))
	for id, rec := range s.sessions {
		if rec == nil || rec.session == nil {
			continue
		}
		result = append(result, domain.StreamingSessionInfo{
			SessionID:    id,
			MediaID:      fmt.Sprint(rec.session.MediaID),
			MediaUUID:    rec.session.MediaUUID,
			UserID:       rec.userID,
			Username:     rec.username,
			PlayMethod:   rec.session.Options.PlayMethod,
			DeviceID:     rec.session.DeviceID,
			ClientName:   rec.session.ClientName,
			StartedAt:    rec.startedAt,
			LastAccessAt: rec.session.LastAccessed(),
		})
	}
	return result
}

func resolveSelectedAudioCodec(item *domain.MediaItem, streams []domain.MediaStream, audioIdx *int) string {
	if audioIdx != nil {
		for _, st := range streams {
			if st.StreamType == domain.StreamTypeAudio && st.StreamIndex == *audioIdx {
				return st.Codec
			}
		}
	}
	for _, st := range streams {
		if st.StreamType == domain.StreamTypeAudio && st.IsDefault {
			return st.Codec
		}
	}
	for _, st := range streams {
		if st.StreamType == domain.StreamTypeAudio {
			return st.Codec
		}
	}
	return item.AudioCodec
}

func containerMatches(actual string, supported []string) bool {
	act := strings.ToLower(strings.TrimSpace(actual))
	if act == "" {
		return false
	}
	actTokens := strings.Split(act, ",")
	for _, sup := range supported {
		sNorm := normalizeContainerName(sup)
		for _, tok := range actTokens {
			if normalizeContainerName(tok) == sNorm {
				return true
			}
		}
	}
	return false
}

func normalizeContainerName(c string) string {
	c = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c), "."))
	switch c {
	case "matroska":
		return "mkv"
	case "m4v":
		return "mp4"
	default:
		return c
	}
}

func codecMatches(actual string, supported []string) bool {
	act := normalizeCodecName(actual)
	if act == "" {
		return false
	}
	for _, sup := range supported {
		if normalizeCodecName(sup) == act {
			return true
		}
	}
	return false
}

func normalizeCodecName(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	switch c {
	case "avc", "avc1", "libx264", "x264":
		return "h264"
	case "h265", "hev1", "hvc1", "libx265", "x265":
		return "hevc"
	case "mp4a":
		return "aac"
	default:
		return c
	}
}

func subtitleContentType(format string) string {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), ".")) {
	case "vtt", "webvtt":
		return "text/vtt; charset=utf-8"
	case "srt":
		return "application/x-subrip; charset=utf-8"
	case "ass", "ssa":
		return "text/x-ssa; charset=utf-8"
	default:
		return ""
	}
}
