package jellyfin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

const playbackTrackingTTL = 6 * time.Hour

type trackedPlayback struct {
	historyID int64
	startedAt time.Time
	userID    int64
}

type userDataHandler struct {
	deps      HandlerDeps
	playH     *playbackHandler
	mu        sync.Mutex
	playbacks map[string]trackedPlayback
}

func newUserDataHandler(deps HandlerDeps, playH *playbackHandler) *userDataHandler {
	return &userDataHandler{
		deps:      deps,
		playH:     playH,
		playbacks: make(map[string]trackedPlayback),
	}
}

type playbackReportRequest struct {
	ItemId        string `json:"ItemId"`
	MediaSourceId string `json:"MediaSourceId"`
	PlaySessionId string `json:"PlaySessionId"`
	PlayMethod    string `json:"PlayMethod"`
	PositionTicks int64  `json:"PositionTicks"`
	IsPaused      bool   `json:"IsPaused"`
}

func (h *userDataHandler) trackPlayback(key string, entry trackedPlayback) {
	now := time.Now().UTC()
	h.mu.Lock()
	for k, v := range h.playbacks {
		if now.Sub(v.startedAt) > playbackTrackingTTL {
			delete(h.playbacks, k)
		}
	}
	if len(h.playbacks) >= 4096 {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range h.playbacks {
			if oldestKey == "" || v.startedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.startedAt
			}
		}
		if oldestKey != "" {
			delete(h.playbacks, oldestKey)
		}
	}
	h.playbacks[key] = entry
	h.mu.Unlock()
}

func (h *userDataHandler) ReportPlaybackStart(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	var req playbackReportRequest
	if err := c.Bind(&req); err != nil {
		return jellyfinError(c, http.StatusBadRequest, "invalid request body")
	}

	itemUUID := domain.NormalizeUUID(req.ItemId)
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "ItemId is required")
	}
	if h.deps.LibraryService == nil {
		return c.NoContent(http.StatusNoContent)
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	if req.PositionTicks > 0 {
		_, _ = h.deps.LibraryService.UpdateProgress(ctx, user, item.ID, req.PositionTicks)
	}

	if h.deps.ActivityService != nil {
		meta := middleware.JellyfinAuthMeta(c)
		sess := middleware.JellyfinSession(c)
		_, clientName, deviceName := resolveClientDeviceInfo(meta, sess)
		playMethod := req.PlayMethod
		if playMethod == "" {
			playMethod = "DirectPlay"
		}
		if histID, histErr := h.deps.ActivityService.StartPlayback(ctx, user.ID, item.ID, clientName, deviceName, playMethod); histErr == nil && histID > 0 {
			key := playbackTrackKey(user.ID, itemUUID, req.PlaySessionId)
			h.trackPlayback(key, trackedPlayback{
				historyID: histID,
				startedAt: time.Now().UTC(),
				userID:    user.ID,
			})
		}
		h.deps.ActivityService.Log(ctx, &user.ID, "jellyfin.playback_start", &item.ID, fmt.Sprintf("%s started playing %q", user.Username, item.Title), "info", "")
	}

	return c.NoContent(http.StatusNoContent)
}

func (h *userDataHandler) ReportPlaybackProgress(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	var req playbackReportRequest
	if err := c.Bind(&req); err != nil {
		return jellyfinError(c, http.StatusBadRequest, "invalid request body")
	}

	itemUUID := domain.NormalizeUUID(req.ItemId)
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "ItemId is required")
	}
	if h.deps.LibraryService == nil {
		return c.NoContent(http.StatusNoContent)
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	if _, err := h.deps.LibraryService.UpdateProgress(ctx, user, item.ID, req.PositionTicks); err != nil {
		return handleServiceError(c, err)
	}

	if item.RuntimeTicks > 0 && req.PositionTicks >= int64(float64(item.RuntimeTicks)*0.9) {
		_, _ = h.deps.LibraryService.SetPlayed(ctx, user, item.ID, true)
	}

	return c.NoContent(http.StatusNoContent)
}

func (h *userDataHandler) ReportPlaybackStopped(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	var req playbackReportRequest
	if err := c.Bind(&req); err != nil {
		return jellyfinError(c, http.StatusBadRequest, "invalid request body")
	}

	itemUUID := domain.NormalizeUUID(req.ItemId)
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "ItemId is required")
	}

	var itemID int64
	ctx := c.Request().Context()
	if h.deps.LibraryService != nil {
		item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
		if err != nil {
			return handleServiceError(c, err)
		}
		itemID = item.ID

		if req.PositionTicks >= 0 {
			_, _ = h.deps.LibraryService.UpdateProgress(ctx, user, item.ID, req.PositionTicks)
		}
		if item.RuntimeTicks > 0 && req.PositionTicks >= int64(float64(item.RuntimeTicks)*0.9) {
			_, _ = h.deps.LibraryService.SetPlayed(ctx, user, item.ID, true)
		}

		if h.deps.ActivityService != nil {
			key := playbackTrackKey(user.ID, itemUUID, req.PlaySessionId)
			h.mu.Lock()
			tracked, ok := h.playbacks[key]
			if ok {
				delete(h.playbacks, key)
			}
			h.mu.Unlock()
			if ok && tracked.historyID > 0 {
				dur := int64(time.Since(tracked.startedAt).Seconds())
				if dur < 0 {
					dur = 0
				}
				_ = h.deps.ActivityService.StopPlayback(ctx, tracked.historyID, dur)
			}
		}
	}

	if req.PlaySessionId != "" && h.deps.MediaService != nil {
		resolvedID := req.PlaySessionId
		if h.playH != nil {
			resolvedID = h.playH.resolveAndDeleteUserAlias(user.ID, itemID, req.PlaySessionId)
		}
		_ = h.deps.MediaService.StopUserSession(resolvedID, user)
	}

	return c.NoContent(http.StatusNoContent)
}

func (h *userDataHandler) MarkPlayed(c echo.Context) error {
	return h.setPlayed(c, true)
}

func (h *userDataHandler) UnmarkPlayed(c echo.Context) error {
	return h.setPlayed(c, false)
}

func (h *userDataHandler) setPlayed(c echo.Context, played bool) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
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

	state, err := h.deps.LibraryService.SetPlayed(ctx, user, item.ID, played)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, mapUserStateToDto(item.UUID, state))
}

func (h *userDataHandler) MarkFavorite(c echo.Context) error {
	return h.setFavorite(c, true)
}

func (h *userDataHandler) UnmarkFavorite(c echo.Context) error {
	return h.setFavorite(c, false)
}

func (h *userDataHandler) setFavorite(c echo.Context, favorite bool) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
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

	state, err := h.deps.LibraryService.SetFavorite(ctx, user, item.ID, favorite)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, mapUserStateToDto(item.UUID, state))
}

func (h *userDataHandler) GetUserData(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	item, err := h.deps.LibraryService.GetItemByUUID(c.Request().Context(), user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, mapUserStateToDto(item.UUID, item.UserState))
}

func (h *userDataHandler) GetDisplayPreferences(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	prefID := strings.TrimSpace(c.Param("displayPreferencesId"))
	if prefID == "" {
		return jellyfinError(c, http.StatusBadRequest, "displayPreferencesId is required")
	}
	client := resolveDisplayPrefClient(c)

	def := DisplayPreferencesDto{
		Id:                 prefID,
		Client:             client,
		CustomPrefs:        map[string]string{},
		PrimaryImageHeight: 250,
		PrimaryImageWidth:  250,
		ShowBackdrop:       true,
		RememberSorting:    true,
		SortBy:             "SortName",
		SortOrder:          "Ascending",
	}

	if h.deps.DisplayPrefRepo == nil {
		return c.JSON(http.StatusOK, def)
	}

	pref, err := h.deps.DisplayPrefRepo.Get(c.Request().Context(), prefID, user.ID, client)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return c.JSON(http.StatusOK, def)
		}
		return handleServiceError(c, err)
	}

	var dto DisplayPreferencesDto
	if pref.Data != "" {
		_ = json.Unmarshal([]byte(pref.Data), &dto)
	}
	dto.Id = prefID
	dto.Client = client
	if dto.CustomPrefs == nil {
		dto.CustomPrefs = map[string]string{}
	}
	return c.JSON(http.StatusOK, dto)
}

func (h *userDataHandler) UpdateDisplayPreferences(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}

	prefID := strings.TrimSpace(c.Param("displayPreferencesId"))
	if prefID == "" {
		return jellyfinError(c, http.StatusBadRequest, "displayPreferencesId is required")
	}

	var dto DisplayPreferencesDto
	if err := c.Bind(&dto); err != nil {
		return jellyfinError(c, http.StatusBadRequest, "invalid display preferences body")
	}

	client := resolveDisplayPrefClient(c)
	if strings.TrimSpace(c.QueryParam("client")) == "" && strings.TrimSpace(dto.Client) != "" {
		client = strings.TrimSpace(dto.Client)
	}
	dto.Id = prefID
	dto.Client = client
	if dto.CustomPrefs == nil {
		dto.CustomPrefs = map[string]string{}
	}

	if h.deps.DisplayPrefRepo != nil {
		raw, err := json.Marshal(dto)
		if err != nil {
			return jellyfinError(c, http.StatusBadRequest, "failed to serialize preferences")
		}
		if err := h.deps.DisplayPrefRepo.Upsert(c.Request().Context(), &domain.DisplayPreference{
			ID:        prefID,
			UserID:    user.ID,
			Client:    client,
			Data:      string(raw),
			UpdatedAt: time.Now().UTC(),
		}); err != nil {
			return handleServiceError(c, err)
		}
	}

	return c.NoContent(http.StatusNoContent)
}

func resolveDisplayPrefClient(c echo.Context) string {
	if cl := strings.TrimSpace(c.QueryParam("client")); cl != "" {
		return cl
	}
	if cl := strings.TrimSpace(c.QueryParam("Client")); cl != "" {
		return cl
	}
	if meta := middleware.JellyfinAuthMeta(c); strings.TrimSpace(meta.Client) != "" {
		return strings.TrimSpace(meta.Client)
	}
	return "emby"
}

func playbackTrackKey(userID int64, itemUUID, playSessionID string) string {
	if playSessionID != "" {
		return fmt.Sprintf("%d:%s:%s", userID, itemUUID, playSessionID)
	}
	return fmt.Sprintf("%d:%s", userID, itemUUID)
}
