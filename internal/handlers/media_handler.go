package handlers

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type MediaHandler struct {
	mediaService   services.MediaService
	imageService   services.ImageService
	libraryService services.LibraryService
}

func NewMediaHandler(
	mediaService services.MediaService,
	imageService services.ImageService,
	libraryService services.LibraryService,
) *MediaHandler {
	return &MediaHandler{
		mediaService:   mediaService,
		imageService:   imageService,
		libraryService: libraryService,
	}
}

type PlaybackInfoRequest struct {
	Preset              string   `json:"preset"`
	PlaybackSeconds     int64    `json:"playback_seconds"`
	DirectPlay          *bool    `json:"direct_play"`
	PlayMethod          string   `json:"play_method"`
	MaxBitrate          int64    `json:"max_bitrate"`
	MaxWidth            int      `json:"max_width"`
	MaxHeight           int      `json:"max_height"`
	AudioStreamIndex    *int     `json:"audio_stream_index"`
	SubtitleStreamIndex *int     `json:"subtitle_stream_index"`
	SupportedContainers []string `json:"supported_containers"`
	SupportedVideo      []string `json:"supported_video"`
	SupportedAudio      []string `json:"supported_audio"`
	DeviceID            string   `json:"device_id"`
	ClientName          string   `json:"client_name"`
	DeviceName          string   `json:"device_name"`
}

func (h *MediaHandler) GetPlaybackInfo(c echo.Context) error {
	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	var req PlaybackInfoRequest
	if c.Request().Body != nil && c.Request().ContentLength != 0 {
		if err := c.Bind(&req); err != nil {
			return HandleError(c, domain.ErrInvalidInput)
		}
	}

	currentUser := middleware.CurrentUser(c)
	resp, err := h.mediaService.GetPlaybackInfo(c.Request().Context(), currentUser, services.PlaybackRequest{
		ItemID:              mediaID,
		Preset:              req.Preset,
		PlaybackSeconds:     req.PlaybackSeconds,
		DirectPlay:          req.DirectPlay,
		PlayMethod:          req.PlayMethod,
		MaxBitrate:          req.MaxBitrate,
		MaxWidth:            req.MaxWidth,
		MaxHeight:           req.MaxHeight,
		AudioStreamIndex:    req.AudioStreamIndex,
		SubtitleStreamIndex: req.SubtitleStreamIndex,
		SupportedContainers: req.SupportedContainers,
		SupportedVideo:      req.SupportedVideo,
		SupportedAudio:      req.SupportedAudio,
		DeviceID:            req.DeviceID,
		ClientName:          req.ClientName,
		DeviceName:          req.DeviceName,
	})
	if err != nil {
		return HandleError(c, err)
	}

	return c.JSON(http.StatusOK, resp)
}

func (h *MediaHandler) GetMasterPlaylist(c echo.Context) error {
	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	id := c.Param("id")
	sessionID := strings.TrimSpace(c.Param("sessionId"))
	if sessionID == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.mediaService.CheckSessionAccess(sessionID, middleware.CurrentUser(c), mediaID); err != nil {
		return HandleError(c, err)
	}

	template := fmt.Sprintf("/api/v1/media/%s/streams/%s/{segment}/stream.ts", url.PathEscape(id), url.PathEscape(sessionID))
	if token := strings.TrimSpace(c.QueryParam("token")); token != "" {
		template += "?token=" + url.QueryEscape(token)
	}

	playlist, err := h.mediaService.GetMasterPlaylist(sessionID, template)
	if err != nil {
		return HandleError(c, err)
	}
	return c.Blob(http.StatusOK, "application/vnd.apple.mpegurl; charset=utf-8", []byte(playlist))
}

func (h *MediaHandler) GetStreamFile(c echo.Context) error {
	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	sessionID := strings.TrimSpace(c.Param("sessionId"))
	if sessionID == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}
	segmentStr := c.Param("segment")
	segmentNo, err := strconv.ParseInt(segmentStr, 10, 64)
	if err != nil || segmentNo < 0 {
		return HandleError(c, domain.ErrInvalidInput)
	}

	if err := h.mediaService.CheckSessionAccess(sessionID, middleware.CurrentUser(c), mediaID); err != nil {
		return HandleError(c, err)
	}

	filePath, err := h.mediaService.GetStreamFile(sessionID, segmentNo)
	if err != nil {
		return HandleError(c, err)
	}

	return c.File(filePath)
}

func (h *MediaHandler) StopSession(c echo.Context) error {
	sessionID := strings.TrimSpace(c.Param("sessionId"))
	if sessionID == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.mediaService.StopUserSession(sessionID, middleware.CurrentUser(c)); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *MediaHandler) GetDirectPlayVideo(c echo.Context) error {
	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	filePath, err := h.mediaService.GetDirectPlayFilePath(c.Request().Context(), middleware.CurrentUser(c), mediaID)
	if err != nil {
		return HandleError(c, err)
	}

	return c.File(filePath)
}

func (h *MediaHandler) GetSubtitle(c echo.Context) error {
	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	streamSpec := strings.TrimSpace(c.Param("streamSpec"))
	if streamSpec == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}

	var idxStr, format string
	if dot := strings.LastIndex(streamSpec, "."); dot >= 0 {
		idxStr = streamSpec[:dot]
		format = streamSpec[dot+1:]
	} else {
		idxStr = streamSpec
		format = strings.TrimSpace(c.QueryParam("format"))
	}
	if format == "" {
		format = "vtt"
	}

	streamIndex, err := strconv.Atoi(idxStr)
	if err != nil || streamIndex < 0 {
		return HandleError(c, domain.ErrInvalidInput)
	}

	data, contentType, err := h.mediaService.GetSubtitleContent(c.Request().Context(), middleware.CurrentUser(c), mediaID, streamIndex, format)
	if err != nil {
		return HandleError(c, err)
	}
	return c.Blob(http.StatusOK, contentType, data)
}

func (h *MediaHandler) GetImage(c echo.Context) error {
	if h.imageService == nil {
		return HandleError(c, domain.ErrNotFound)
	}

	mediaID, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	artType := strings.ToLower(strings.TrimSpace(c.Param("type")))
	if artType == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}

	maxWidth := parseQueryInt(c, "maxWidth", 0)
	if maxWidth == 0 {
		maxWidth = parseQueryInt(c, "max_width", 0)
	}
	maxHeight := parseQueryInt(c, "maxHeight", 0)
	if maxHeight == 0 {
		maxHeight = parseQueryInt(c, "max_height", 0)
	}
	quality := parseQueryInt(c, "quality", 0)

	data, contentType, etag, err := h.imageService.GetImage(c.Request().Context(), mediaID, artType, maxWidth, maxHeight, quality)
	if err != nil {
		return HandleError(c, err)
	}

	if etag != "" {
		quoted := `"` + etag + `"`
		c.Response().Header().Set("ETag", quoted)
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")

		if inm := strings.TrimSpace(c.Request().Header.Get("If-None-Match")); inm != "" {
			cleanInm := strings.TrimPrefix(inm, "W/")
			cleanInm = strings.Trim(cleanInm, `" `)
			if cleanInm == etag || inm == quoted || inm == "*" {
				return c.NoContent(http.StatusNotModified)
			}
		}
	} else {
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")
	}

	return c.Blob(http.StatusOK, contentType, data)
}
