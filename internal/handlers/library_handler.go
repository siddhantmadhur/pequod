package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type LibraryHandler struct {
	libraryService services.LibraryService
}

func NewLibraryHandler(libraryService services.LibraryService) *LibraryHandler {
	return &LibraryHandler{
		libraryService: libraryService,
	}
}

func (h *LibraryHandler) GetLibraries(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)
	libraries, err := h.libraryService.GetLibraries(c.Request().Context(), currentUser)
	if err != nil {
		return HandleError(c, err)
	}
	if libraries == nil {
		libraries = []domain.MediaLibrary{}
	}
	return c.JSON(http.StatusOK, libraries)
}

type AddLibraryRequest struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	MediaType   string `json:"media_type"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (h *LibraryHandler) AddLibrary(c echo.Context) error {
	var req AddLibraryRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	mediaType := strings.TrimSpace(req.MediaType)
	if mediaType == "" {
		mediaType = strings.TrimSpace(req.Type)
	}
	if strings.TrimSpace(req.Path) == "" || mediaType == "" {
		return HandleError(c, domain.ErrInvalidInput)
	}

	currentUser := middleware.CurrentUser(c)
	lib, err := h.libraryService.AddLibrary(c.Request().Context(), currentUser, req.Name, req.Path, mediaType, req.Description)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, lib)
}

type UpdateLibraryRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	ScanEnabled *bool   `json:"scan_enabled"`
}

func (h *LibraryHandler) UpdateLibrary(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}

	var req UpdateLibraryRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	lib, err := h.libraryService.UpdateLibrary(c.Request().Context(), id, req.Name, req.Description, req.ScanEnabled)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, lib)
}

func (h *LibraryHandler) DeleteLibrary(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.DeleteLibrary(c.Request().Context(), id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *LibraryHandler) TriggerScan(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.TriggerScan(c.Request().Context(), id); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusAccepted, map[string]string{
		"message": "Library scan started",
	})
}

func (h *LibraryHandler) QueryItems(c echo.Context) error {
	currentUser := middleware.CurrentUser(c)

	libID, err := parseQueryInt64Ptr(c, "library_id")
	if err != nil {
		return HandleError(c, err)
	}
	parentID, err := parseQueryInt64Ptr(c, "parent_id")
	if err != nil {
		return HandleError(c, err)
	}
	seriesID, err := parseQueryInt64Ptr(c, "series_id")
	if err != nil {
		return HandleError(c, err)
	}
	isPlayed, err := parseQueryBoolPtr(c, "is_played")
	if err != nil {
		return HandleError(c, err)
	}
	isFavorite, err := parseQueryBoolPtr(c, "is_favorite")
	if err != nil {
		return HandleError(c, err)
	}
	isResume, err := parseQueryBoolPtr(c, "is_resume")
	if err != nil {
		return HandleError(c, err)
	}
	recursivePtr, err := parseQueryBoolPtr(c, "recursive")
	if err != nil {
		return HandleError(c, err)
	}
	recursive := false
	if recursivePtr != nil {
		recursive = *recursivePtr
	}

	searchTerm := strings.TrimSpace(c.QueryParam("q"))
	if searchTerm == "" {
		searchTerm = strings.TrimSpace(c.QueryParam("search"))
	}

	offset := parseQueryInt(c, "offset", 0)
	limit := parseQueryInt(c, "limit", 50)

	filter := repository.ItemFilter{
		LibraryID:  libID,
		ParentID:   parentID,
		SeriesID:   seriesID,
		MediaTypes: splitQueryValues(c.QueryParams()["media_type"]),
		Genres:     splitQueryValues(c.QueryParams()["genre"]),
		SearchTerm: searchTerm,
		IsPlayed:   isPlayed,
		IsFavorite: isFavorite,
		IsResume:   isResume,
		Recursive:  recursive,
		SortBy:     strings.TrimSpace(c.QueryParam("sort_by")),
		SortOrder:  strings.TrimSpace(c.QueryParam("sort_order")),
		Offset:     offset,
		Limit:      limit,
	}

	items, total, err := h.libraryService.QueryItems(c.Request().Context(), currentUser, filter)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"items": items,
		"total": total,
	})
}

func (h *LibraryHandler) GetItem(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	item, err := h.libraryService.GetItem(c.Request().Context(), middleware.CurrentUser(c), id)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, item)
}

func (h *LibraryHandler) GetItemChildren(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	items, err := h.libraryService.GetChildren(c.Request().Context(), middleware.CurrentUser(c), id)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, items)
}

func (h *LibraryHandler) GetContinueWatching(c echo.Context) error {
	limit := parseQueryInt(c, "limit", 20)
	items, err := h.libraryService.GetContinueWatching(c.Request().Context(), middleware.CurrentUser(c), limit)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, items)
}

func (h *LibraryHandler) GetNextUp(c echo.Context) error {
	seriesID, err := parseQueryInt64Ptr(c, "series_id")
	if err != nil {
		return HandleError(c, err)
	}
	limit := parseQueryInt(c, "limit", 20)
	items, err := h.libraryService.GetNextUp(c.Request().Context(), middleware.CurrentUser(c), seriesID, limit)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, items)
}

func (h *LibraryHandler) GetLatest(c echo.Context) error {
	libID, err := parseQueryInt64Ptr(c, "library_id")
	if err != nil {
		return HandleError(c, err)
	}
	limit := parseQueryInt(c, "limit", 20)
	items, err := h.libraryService.GetLatest(c.Request().Context(), middleware.CurrentUser(c), libID, limit)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, items)
}

func (h *LibraryHandler) Search(c echo.Context) error {
	libID, err := parseQueryInt64Ptr(c, "library_id")
	if err != nil {
		return HandleError(c, err)
	}
	searchTerm := strings.TrimSpace(c.QueryParam("q"))
	if searchTerm == "" {
		searchTerm = strings.TrimSpace(c.QueryParam("search"))
	}
	offset := parseQueryInt(c, "offset", 0)
	limit := parseQueryInt(c, "limit", 30)

	items, total, err := h.libraryService.QueryItems(c.Request().Context(), middleware.CurrentUser(c), repository.ItemFilter{
		LibraryID:  libID,
		MediaTypes: splitQueryValues(c.QueryParams()["media_type"]),
		SearchTerm: searchTerm,
		Recursive:  true,
		Offset:     offset,
		Limit:      limit,
	})
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"items": items,
		"total": total,
	})
}

type UpdateProgressRequest struct {
	PositionTicks   *int64   `json:"position_ticks"`
	PositionSeconds *float64 `json:"position_seconds"`
}

func (h *LibraryHandler) UpdateProgress(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	var req UpdateProgressRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	var ticks int64
	if req.PositionTicks != nil {
		ticks = *req.PositionTicks
	} else if req.PositionSeconds != nil {
		ticks = int64(*req.PositionSeconds * 10_000_000)
	} else {
		return HandleError(c, domain.ErrInvalidInput)
	}

	state, err := h.libraryService.UpdateProgress(c.Request().Context(), middleware.CurrentUser(c), id, ticks)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *LibraryHandler) MarkPlayed(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	state, err := h.libraryService.SetPlayed(c.Request().Context(), middleware.CurrentUser(c), id, true)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *LibraryHandler) MarkUnplayed(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	state, err := h.libraryService.SetPlayed(c.Request().Context(), middleware.CurrentUser(c), id, false)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *LibraryHandler) MarkFavorite(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	state, err := h.libraryService.SetFavorite(c.Request().Context(), middleware.CurrentUser(c), id, true)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *LibraryHandler) UnmarkFavorite(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	state, err := h.libraryService.SetFavorite(c.Request().Context(), middleware.CurrentUser(c), id, false)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, state)
}

func (h *LibraryHandler) ListCollections(c echo.Context) error {
	cols, err := h.libraryService.ListCollections(c.Request().Context())
	if err != nil {
		return HandleError(c, err)
	}
	if cols == nil {
		cols = []domain.Collection{}
	}
	return c.JSON(http.StatusOK, cols)
}

type CreateCollectionRequest struct {
	Name     string  `json:"name"`
	Overview string  `json:"overview"`
	ItemIDs  []int64 `json:"item_ids"`
}

func (h *LibraryHandler) CreateCollection(c echo.Context) error {
	var req CreateCollectionRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}
	col, err := h.libraryService.CreateCollection(c.Request().Context(), middleware.CurrentUser(c), req.Name, req.Overview, req.ItemIDs)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, col)
}

func (h *LibraryHandler) GetCollection(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	col, items, err := h.libraryService.GetCollection(c.Request().Context(), middleware.CurrentUser(c), id)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"collection": col,
		"items":      items,
	})
}

func (h *LibraryHandler) DeleteCollection(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.DeleteCollection(c.Request().Context(), middleware.CurrentUser(c), id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

type ItemIDsRequest struct {
	ItemIDs []int64 `json:"item_ids"`
}

func (h *LibraryHandler) AddCollectionItems(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	var req ItemIDsRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.libraryService.AddCollectionItems(c.Request().Context(), middleware.CurrentUser(c), id, req.ItemIDs); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"message": "Items added to collection",
	})
}

func (h *LibraryHandler) RemoveCollectionItems(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	itemIDs, err := parseItemIDsBodyOrQuery(c)
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.RemoveCollectionItems(c.Request().Context(), middleware.CurrentUser(c), id, itemIDs); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *LibraryHandler) ListPlaylists(c echo.Context) error {
	playlists, err := h.libraryService.ListPlaylists(c.Request().Context(), middleware.CurrentUser(c))
	if err != nil {
		return HandleError(c, err)
	}
	if playlists == nil {
		playlists = []domain.Playlist{}
	}
	return c.JSON(http.StatusOK, playlists)
}

type CreatePlaylistRequest struct {
	Name      string  `json:"name"`
	MediaType string  `json:"media_type"`
	ItemIDs   []int64 `json:"item_ids"`
}

func (h *LibraryHandler) CreatePlaylist(c echo.Context) error {
	var req CreatePlaylistRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}
	pl, err := h.libraryService.CreatePlaylist(c.Request().Context(), middleware.CurrentUser(c), req.Name, req.MediaType, req.ItemIDs)
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusCreated, pl)
}

func (h *LibraryHandler) GetPlaylist(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	pl, items, err := h.libraryService.GetPlaylist(c.Request().Context(), middleware.CurrentUser(c), id)
	if err != nil {
		return HandleError(c, err)
	}
	if items == nil {
		items = []domain.MediaItem{}
	}
	return c.JSON(http.StatusOK, map[string]interface{}{
		"playlist": pl,
		"items":    items,
	})
}

func (h *LibraryHandler) DeletePlaylist(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.DeletePlaylist(c.Request().Context(), middleware.CurrentUser(c), id); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *LibraryHandler) AddPlaylistItems(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	var req ItemIDsRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if err := h.libraryService.AddPlaylistItems(c.Request().Context(), middleware.CurrentUser(c), id, req.ItemIDs); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"message": "Items added to playlist",
	})
}

func (h *LibraryHandler) RemovePlaylistItems(c echo.Context) error {
	id, err := parseIDParam(c, "id")
	if err != nil {
		return HandleError(c, err)
	}
	itemIDs, err := parseItemIDsBodyOrQuery(c)
	if err != nil {
		return HandleError(c, err)
	}
	if err := h.libraryService.RemovePlaylistItems(c.Request().Context(), middleware.CurrentUser(c), id, itemIDs); err != nil {
		return HandleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func splitQueryValues(values []string) []string {
	var out []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func parseItemIDsBodyOrQuery(c echo.Context) ([]int64, error) {
	if c.Request().Body != nil && c.Request().ContentLength != 0 {
		var req ItemIDsRequest
		if err := c.Bind(&req); err != nil {
			return nil, domain.ErrInvalidInput
		}
		if len(req.ItemIDs) > 0 {
			return req.ItemIDs, nil
		}
	}

	rawIDs := strings.TrimSpace(c.QueryParam("ids"))
	if rawIDs == "" {
		return []int64{}, nil
	}
	parts := strings.Split(rawIDs, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		id, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || id <= 0 {
			return nil, domain.ErrInvalidInput
		}
		out = append(out, id)
	}
	return out, nil
}
