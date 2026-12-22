package jellyfin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type sessionAliasEntry struct {
	userID    int64
	itemID    int64
	sessionID string
}

type playbackHandler struct {
	deps       HandlerDeps
	mu         sync.RWMutex
	sessionMap map[string]sessionAliasEntry // requested PlaySessionId -> (userID, itemID, MediaService sessionID)
}

func newPlaybackHandler(deps HandlerDeps) *playbackHandler {
	return &playbackHandler{
		deps:       deps,
		sessionMap: make(map[string]sessionAliasEntry),
	}
}

func (h *playbackHandler) getAlias(requested string) (sessionAliasEntry, bool) {
	if requested == "" {
		return sessionAliasEntry{}, false
	}
	h.mu.RLock()
	entry, ok := h.sessionMap[requested]
	h.mu.RUnlock()
	return entry, ok
}

func (h *playbackHandler) resolveAndDeleteUserAlias(userID, itemID int64, requested string) string {
	if requested == "" {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if entry, ok := h.sessionMap[requested]; ok && entry.userID == userID && (itemID == 0 || entry.itemID == itemID) {
		delete(h.sessionMap, requested)
		return entry.sessionID
	}
	return requested
}

func (h *playbackHandler) setSessionAlias(userID, itemID int64, requested, actual string) {
	if requested == "" || actual == "" || requested == actual {
		return
	}
	h.mu.Lock()
	if len(h.sessionMap) > 1024 && h.deps.MediaService != nil {
		active := make(map[string]struct{})
		for _, s := range h.deps.MediaService.GetAllSessions() {
			active[s.SessionID] = struct{}{}
		}
		for k, entry := range h.sessionMap {
			if _, ok := active[entry.sessionID]; !ok {
				delete(h.sessionMap, k)
			}
		}
	}
	h.sessionMap[requested] = sessionAliasEntry{
		userID:    userID,
		itemID:    itemID,
		sessionID: actual,
	}
	h.mu.Unlock()
}

func (h *playbackHandler) deleteSessionAlias(requested string) {
	if requested == "" {
		return
	}
	h.mu.Lock()
	delete(h.sessionMap, requested)
	h.mu.Unlock()
}

func (h *playbackHandler) deleteUserAliasAndValue(userID int64, isAdmin bool, requested, actual string) {
	if requested == "" && actual == "" {
		return
	}
	h.mu.Lock()
	for k, entry := range h.sessionMap {
		if !isAdmin && entry.userID != userID {
			continue
		}
		if (requested != "" && (k == requested || entry.sessionID == requested)) ||
			(actual != "" && (k == actual || entry.sessionID == actual)) {
			delete(h.sessionMap, k)
		}
	}
	h.mu.Unlock()
}

type playbackInfoRequestBody struct {
	MediaSourceId       string `json:"MediaSourceId"`
	MaxStreamingBitrate int64  `json:"MaxStreamingBitrate"`
	StartTimeTicks      int64  `json:"StartTimeTicks"`
	AudioStreamIndex    *int   `json:"AudioStreamIndex"`
	SubtitleStreamIndex *int   `json:"SubtitleStreamIndex"`
	EnableDirectPlay    *bool  `json:"EnableDirectPlay"`
	EnableDirectStream  *bool  `json:"EnableDirectStream"`
	EnableTranscoding   *bool  `json:"EnableTranscoding"`
	DeviceProfile       *struct {
		DirectPlayProfiles []struct {
			Container  string `json:"Container"`
			VideoCodec string `json:"VideoCodec"`
			AudioCodec string `json:"AudioCodec"`
			Type       string `json:"Type"`
		} `json:"DirectPlayProfiles"`
	} `json:"DeviceProfile"`
}

func (h *playbackHandler) GetPlaybackInfo(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	var body playbackInfoRequestBody
	if c.Request().Method == http.MethodPost && c.Request().Body != nil {
		if bindErr := c.Bind(&body); bindErr != nil && !errors.Is(bindErr, io.EOF) {
			if !strings.Contains(bindErr.Error(), "EOF") {
				return jellyfinError(c, http.StatusBadRequest, "invalid playback info request body")
			}
		}
	}

	maxBitrate := body.MaxStreamingBitrate
	if q := parseInt64Query(c, "MaxStreamingBitrate", 0); q > 0 {
		maxBitrate = q
	}
	startTicks := body.StartTimeTicks
	if q := parseInt64Query(c, "StartTimeTicks", 0); q > 0 {
		startTicks = q
	}
	audioIdx := body.AudioStreamIndex
	if hasQueryParam(c, "AudioStreamIndex") {
		v := parseIntQuery(c, "AudioStreamIndex", 0)
		audioIdx = &v
	}
	subIdx := body.SubtitleStreamIndex
	if hasQueryParam(c, "SubtitleStreamIndex") {
		v := parseIntQuery(c, "SubtitleStreamIndex", 0)
		subIdx = &v
	}

	var directPlayPtr *bool
	if body.EnableDirectPlay != nil && !*body.EnableDirectPlay {
		if body.EnableDirectStream == nil || !*body.EnableDirectStream {
			b := false
			directPlayPtr = &b
		}
	}
	if hasQueryParam(c, "EnableDirectPlay") && !parseBoolQuery(c, "EnableDirectPlay") {
		if !hasQueryParam(c, "EnableDirectStream") || !parseBoolQuery(c, "EnableDirectStream") {
			b := false
			directPlayPtr = &b
		}
	}

	disableTranscoding := (body.EnableTranscoding != nil && !*body.EnableTranscoding) ||
		(hasQueryParam(c, "EnableTranscoding") && !parseBoolQuery(c, "EnableTranscoding"))

	reqUser := user
	if disableTranscoding {
		uCopy := *user
		uCopy.Permissions.AllowTranscoding = false
		reqUser = &uCopy
	}

	var supportedContainers, supportedVideo, supportedAudio []string
	if body.DeviceProfile != nil {
		for _, p := range body.DeviceProfile.DirectPlayProfiles {
			if p.Type != "" && !strings.EqualFold(p.Type, "Video") {
				continue
			}
			supportedContainers = append(supportedContainers, splitNonEmpty(p.Container, ",")...)
			supportedVideo = append(supportedVideo, splitNonEmpty(p.VideoCodec, ",")...)
			supportedAudio = append(supportedAudio, splitNonEmpty(p.AudioCodec, ",")...)
		}
	}

	meta := middleware.JellyfinAuthMeta(c)
	sess := middleware.JellyfinSession(c)
	deviceID, clientName, deviceName := resolveClientDeviceInfo(meta, sess)

	pbResp, err := h.deps.MediaService.GetPlaybackInfo(ctx, reqUser, services.PlaybackRequest{
		ItemID:              item.ID,
		PlaybackSeconds:     startTicks / 10_000_000,
		DirectPlay:          directPlayPtr,
		MaxBitrate:          maxBitrate,
		AudioStreamIndex:    audioIdx,
		SubtitleStreamIndex: subIdx,
		SupportedContainers: supportedContainers,
		SupportedVideo:      supportedVideo,
		SupportedAudio:      supportedAudio,
		DeviceID:            deviceID,
		ClientName:          clientName,
		DeviceName:          deviceName,
	})
	if err != nil {
		return handleServiceError(c, err)
	}

	token := middleware.JellyfinToken(c)
	playSessionID := pbResp.SessionID
	if playSessionID == "" {
		playSessionID = domain.NewUUID()
	}

	ms := buildMediaSourceInfo(*item, reqUser, token, playSessionID)
	if pbResp.PlayMethod != "" && pbResp.PlayMethod != "DirectPlay" {
		ms.SupportsDirectPlay = false
		ms.SupportsDirectStream = false
		ms.DirectStreamUrl = ""
	}

	return c.JSON(http.StatusOK, PlaybackInfoResponse{
		MediaSources:  []MediaSourceInfo{ms},
		PlaySessionId: playSessionID,
	})
}

func (h *playbackHandler) GetMasterPlaylist(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	token := middleware.JellyfinToken(c)
	mountPrefix := resolveMountPrefix(c, h.deps)
	buildTemplate := func(sessionID string) string {
		tmpl := fmt.Sprintf("%s/Videos/%s/hls1/%s/{segment}.ts", mountPrefix, itemUUID, url.PathEscape(sessionID))
		if token != "" {
			tmpl += "?api_key=" + url.QueryEscape(token)
		}
		return tmpl
	}

	playSessionID := strings.TrimSpace(c.QueryParam("PlaySessionId"))
	if playSessionID == "" {
		playSessionID = strings.TrimSpace(c.QueryParam("playSessionId"))
	}

	var playlist string
	if playSessionID != "" {
		candID := playSessionID
		if entry, ok := h.getAlias(playSessionID); ok {
			candID = entry.sessionID
		}
		accErr := h.deps.MediaService.CheckSessionAccess(candID, user, item.ID)
		if accErr == nil {
			playlist, err = h.deps.MediaService.GetMasterPlaylist(candID, buildTemplate(candID))
			if err != nil {
				if !errors.Is(err, domain.ErrSessionNotFound) {
					return handleServiceError(c, err)
				}
				h.deleteSessionAlias(playSessionID)
			}
		} else if errors.Is(accErr, domain.ErrSessionNotFound) || errors.Is(accErr, domain.ErrNotFound) {
			h.deleteSessionAlias(playSessionID)
		} else {
			return handleServiceError(c, accErr)
		}
	}

	if playlist == "" {
		// Create a transcode session on demand.
		meta := middleware.JellyfinAuthMeta(c)
		sess := middleware.JellyfinSession(c)
		deviceID, clientName, deviceName := resolveClientDeviceInfo(meta, sess)

		maxBitrate := parseInt64Query(c, "MaxStreamingBitrate", 0)
		if maxBitrate <= 0 {
			maxBitrate = parseInt64Query(c, "VideoBitrate", 0)
		}
		maxWidth := parseIntQuery(c, "MaxWidth", 0)
		maxHeight := parseIntQuery(c, "MaxHeight", 0)
		startTicks := parseInt64Query(c, "StartTimeTicks", 0)

		var audioIdx *int
		if hasQueryParam(c, "AudioStreamIndex") {
			v := parseIntQuery(c, "AudioStreamIndex", 0)
			audioIdx = &v
		}
		var subIdx *int
		if hasQueryParam(c, "SubtitleStreamIndex") {
			v := parseIntQuery(c, "SubtitleStreamIndex", 0)
			subIdx = &v
		}

		pbResp, pbErr := h.deps.MediaService.GetPlaybackInfo(ctx, user, services.PlaybackRequest{
			ItemID:              item.ID,
			PlaybackSeconds:     startTicks / 10_000_000,
			PlayMethod:          "Transcode",
			MaxBitrate:          maxBitrate,
			MaxWidth:            maxWidth,
			MaxHeight:           maxHeight,
			AudioStreamIndex:    audioIdx,
			SubtitleStreamIndex: subIdx,
			DeviceID:            deviceID,
			ClientName:          clientName,
			DeviceName:          deviceName,
		})
		if pbErr != nil {
			return handleServiceError(c, pbErr)
		}

		if playSessionID != "" {
			h.setSessionAlias(user.ID, item.ID, playSessionID, pbResp.SessionID)
		}
		playlist, err = h.deps.MediaService.GetMasterPlaylist(pbResp.SessionID, buildTemplate(pbResp.SessionID))
		if err != nil {
			return handleServiceError(c, err)
		}
	}

	c.Response().Header().Set("Content-Type", "application/vnd.apple.mpegurl; charset=utf-8")
	c.Response().Header().Set("Content-Length", fmt.Sprint(len(playlist)))
	if c.Request().Method == http.MethodHead {
		return c.NoContent(http.StatusOK)
	}
	return c.Blob(http.StatusOK, "application/vnd.apple.mpegurl; charset=utf-8", []byte(playlist))
}

func (h *playbackHandler) GetHLSSegment(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}
	item, err := h.deps.LibraryService.GetItemByUUID(c.Request().Context(), user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	rawPlaylistID := strings.TrimSpace(c.Param("playlistId"))
	segParam := strings.TrimSpace(c.Param("segment"))
	if rawPlaylistID == "" || segParam == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid segment request")
	}

	playlistID := rawPlaylistID
	if entry, ok := h.getAlias(rawPlaylistID); ok {
		playlistID = entry.sessionID
	}
	if err := h.deps.MediaService.CheckSessionAccess(playlistID, user, item.ID); err != nil {
		return handleServiceError(c, err)
	}

	segStr := strings.ToLower(segParam)
	segStr = strings.TrimSuffix(segStr, ".ts")
	segStr = strings.TrimPrefix(segStr, "master")
	segNo, err := strconv.ParseInt(segStr, 10, 64)
	if err != nil || segNo < 0 {
		return jellyfinError(c, http.StatusBadRequest, "invalid segment number")
	}

	segPath, err := h.deps.MediaService.GetStreamFile(playlistID, segNo)
	if err != nil {
		return handleServiceError(c, err)
	}

	c.Response().Header().Set("Content-Type", "video/mp2t")
	http.ServeFile(c.Response(), c.Request(), segPath)
	return nil
}

func (h *playbackHandler) DirectStream(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	target := strings.ToLower(strings.TrimSpace(c.Param("streamTarget")))
	if target != "stream" && !strings.HasPrefix(target, "stream.") {
		return jellyfinError(c, http.StatusNotFound, "stream target not found")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	filePath, err := h.deps.MediaService.GetDirectPlayFilePath(ctx, user, item.ID)
	if err != nil {
		return handleServiceError(c, err)
	}

	http.ServeFile(c.Response(), c.Request(), filePath)
	return nil
}

func (h *playbackHandler) DownloadItem(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if !user.Permissions.AllowDownload {
		return jellyfinError(c, http.StatusForbidden, "download is not permitted for this user")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	filePath, err := h.deps.MediaService.GetDirectPlayFilePath(ctx, user, item.ID)
	if err != nil {
		return handleServiceError(c, err)
	}

	filename := filepath.Base(filePath)
	c.Response().Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(filename, `"`, "")))
	http.ServeFile(c.Response(), c.Request(), filePath)
	return nil
}

func (h *playbackHandler) GetSubtitle(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil || h.deps.MediaService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "media service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	idx, err := strconv.Atoi(strings.TrimSpace(c.Param("index")))
	if err != nil || idx < 0 {
		return jellyfinError(c, http.StatusBadRequest, "invalid subtitle index")
	}

	streamFile := strings.TrimSpace(c.Param("streamFile"))
	format := strings.ToLower(strings.TrimPrefix(filepath.Ext(streamFile), "."))
	if format == "" {
		format = "vtt"
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	data, ct, err := h.deps.MediaService.GetSubtitleContent(ctx, user, item.ID, idx, format)
	if err != nil {
		return handleServiceError(c, err)
	}

	return c.Blob(http.StatusOK, ct, data)
}

func (h *playbackHandler) DeleteActiveEncodings(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.MediaService == nil {
		return c.NoContent(http.StatusNoContent)
	}

	playSessionID := strings.TrimSpace(c.QueryParam("PlaySessionId"))
	if playSessionID == "" {
		playSessionID = strings.TrimSpace(c.QueryParam("playSessionId"))
	}
	if playSessionID != "" {
		resolvedID := playSessionID
		if entry, ok := h.getAlias(playSessionID); ok {
			resolvedID = entry.sessionID
		}
		if err := h.deps.MediaService.StopUserSession(resolvedID, user); err != nil {
			if !errors.Is(err, domain.ErrSessionNotFound) {
				return handleServiceError(c, err)
			}
		}
		h.deleteUserAliasAndValue(user.ID, user.IsAdmin(), playSessionID, resolvedID)
		return c.NoContent(http.StatusNoContent)
	}

	deviceID := strings.TrimSpace(c.QueryParam("DeviceId"))
	if deviceID == "" {
		deviceID = strings.TrimSpace(c.QueryParam("deviceId"))
	}
	if deviceID == "" {
		if sess := middleware.JellyfinSession(c); sess != nil {
			deviceID = sess.DeviceID
		}
	}
	if deviceID != "" {
		h.deps.MediaService.StopDeviceSessions(user.ID, deviceID)
	}
	return c.NoContent(http.StatusNoContent)
}

func resolveMountPrefix(c echo.Context, deps HandlerDeps) string {
	if c != nil && c.Request() != nil && c.Request().URL != nil {
		p := c.Request().URL.Path
		if idx := strings.Index(p, "/Videos/"); idx >= 0 {
			return strings.TrimRight(p[:idx], "/")
		}
	}
	if deps.Config != nil && deps.Config.JellyfinBasePath != "" && deps.Config.JellyfinBasePath != "/" {
		return strings.TrimRight(deps.Config.JellyfinBasePath, "/")
	}
	return ""
}

func resolveClientDeviceInfo(meta middleware.MediaBrowserAuth, sess *domain.Session) (deviceID, clientName, deviceName string) {
	deviceID = strings.TrimSpace(meta.DeviceID)
	clientName = strings.TrimSpace(meta.Client)
	deviceName = strings.TrimSpace(meta.Device)
	if sess != nil {
		if deviceID == "" {
			deviceID = sess.DeviceID
		}
		if clientName == "" {
			clientName = sess.ClientName
		}
		if deviceName == "" {
			deviceName = sess.DeviceName
		}
	}
	return deviceID, clientName, deviceName
}
