package jellyfin

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
)

type collectionsHandler struct {
	deps HandlerDeps
}

func newCollectionsHandler(deps HandlerDeps) *collectionsHandler {
	return &collectionsHandler{deps: deps}
}

type collectionRequest struct {
	Name     string   `json:"Name"`
	Overview string   `json:"Overview"`
	Ids      []string `json:"Ids"`
}

type playlistRequest struct {
	Name      string   `json:"Name"`
	MediaType string   `json:"MediaType"`
	Ids       []string `json:"Ids"`
}

type itemIDsRequest struct {
	Ids      []string `json:"Ids"`
	EntryIds []string `json:"EntryIds"`
}

func (h *collectionsHandler) CreateCollection(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	var body collectionRequest
	if c.Request().ContentLength != 0 {
		_ = c.Bind(&body)
	}

	name := strings.TrimSpace(c.QueryParam("Name"))
	if name == "" {
		name = strings.TrimSpace(c.QueryParam("name"))
	}
	if name == "" {
		name = strings.TrimSpace(body.Name)
	}
	if name == "" {
		return jellyfinError(c, http.StatusBadRequest, "collection name is required")
	}

	rawUUIDs := body.Ids
	if q := strings.TrimSpace(c.QueryParam("Ids")); q != "" {
		rawUUIDs = append(rawUUIDs, splitNonEmpty(q, ",")...)
	} else if q := strings.TrimSpace(c.QueryParam("ids")); q != "" {
		rawUUIDs = append(rawUUIDs, splitNonEmpty(q, ",")...)
	}

	ctx := c.Request().Context()
	itemIDs, err := h.resolveItemUUIDs(ctx, user, rawUUIDs)
	if err != nil {
		return handleServiceError(c, err)
	}

	col, err := h.deps.LibraryService.CreateCollection(ctx, user, name, body.Overview, itemIDs)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, CollectionCreationResult{
		Id: domain.NormalizeUUID(col.UUID),
	})
}

func (h *collectionsHandler) AddCollectionItems(c echo.Context) error {
	return h.mutateCollectionItems(c, true)
}

func (h *collectionsHandler) RemoveCollectionItems(c echo.Context) error {
	return h.mutateCollectionItems(c, false)
}

func (h *collectionsHandler) mutateCollectionItems(c echo.Context, add bool) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	colUUID := domain.NormalizeUUID(c.Param("collectionId"))
	if colUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid collection id")
	}

	ctx := c.Request().Context()
	col, _, err := h.deps.LibraryService.GetCollectionByUUID(ctx, user, colUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	rawUUIDs := extractIDsFromRequest(c)
	itemIDs, err := h.resolveItemUUIDs(ctx, user, rawUUIDs)
	if err != nil {
		return handleServiceError(c, err)
	}

	if add {
		err = h.deps.LibraryService.AddCollectionItems(ctx, user, col.ID, itemIDs)
	} else {
		err = h.deps.LibraryService.RemoveCollectionItems(ctx, user, col.ID, itemIDs)
	}
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *collectionsHandler) CreatePlaylist(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	var body playlistRequest
	if c.Request().ContentLength != 0 {
		_ = c.Bind(&body)
	}

	name := strings.TrimSpace(c.QueryParam("Name"))
	if name == "" {
		name = strings.TrimSpace(c.QueryParam("name"))
	}
	if name == "" {
		name = strings.TrimSpace(body.Name)
	}
	if name == "" {
		return jellyfinError(c, http.StatusBadRequest, "playlist name is required")
	}

	mediaType := strings.TrimSpace(c.QueryParam("MediaType"))
	if mediaType == "" {
		mediaType = strings.TrimSpace(body.MediaType)
	}
	if mediaType == "" {
		mediaType = "Video"
	}

	rawUUIDs := body.Ids
	if q := strings.TrimSpace(c.QueryParam("Ids")); q != "" {
		rawUUIDs = append(rawUUIDs, splitNonEmpty(q, ",")...)
	} else if q := strings.TrimSpace(c.QueryParam("ids")); q != "" {
		rawUUIDs = append(rawUUIDs, splitNonEmpty(q, ",")...)
	}

	ctx := c.Request().Context()
	itemIDs, err := h.resolveItemUUIDs(ctx, user, rawUUIDs)
	if err != nil {
		return handleServiceError(c, err)
	}

	pl, err := h.deps.LibraryService.CreatePlaylist(ctx, user, name, mediaType, itemIDs)
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.JSON(http.StatusOK, PlaylistCreationResult{
		Id: domain.NormalizeUUID(pl.UUID),
	})
}

func (h *collectionsHandler) GetPlaylistItems(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	plUUID := domain.NormalizeUUID(c.Param("playlistId"))
	if plUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid playlist id")
	}

	ctx := c.Request().Context()
	_, items, err := h.deps.LibraryService.GetPlaylistByUUID(ctx, user, plUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
	}

	startIndex := parseIntQuery(c, "StartIndex", 0)
	limit := parseIntQuery(c, "Limit", 0)
	paged, total := paginateSlice(dtos, startIndex, limit)

	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            paged,
		TotalRecordCount: total,
		StartIndex:       startIndex,
	})
}

func (h *collectionsHandler) AddPlaylistItems(c echo.Context) error {
	return h.mutatePlaylistItems(c, true)
}

func (h *collectionsHandler) RemovePlaylistItems(c echo.Context) error {
	return h.mutatePlaylistItems(c, false)
}

func (h *collectionsHandler) mutatePlaylistItems(c echo.Context, add bool) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusInternalServerError, "library service unavailable")
	}

	plUUID := domain.NormalizeUUID(c.Param("playlistId"))
	if plUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid playlist id")
	}

	ctx := c.Request().Context()
	pl, _, err := h.deps.LibraryService.GetPlaylistByUUID(ctx, user, plUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	rawUUIDs := extractIDsFromRequest(c)
	itemIDs, err := h.resolveItemUUIDs(ctx, user, rawUUIDs)
	if err != nil {
		return handleServiceError(c, err)
	}

	if add {
		err = h.deps.LibraryService.AddPlaylistItems(ctx, user, pl.ID, itemIDs)
	} else {
		err = h.deps.LibraryService.RemovePlaylistItems(ctx, user, pl.ID, itemIDs)
	}
	if err != nil {
		return handleServiceError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *collectionsHandler) resolveItemUUIDs(ctx context.Context, user *domain.User, rawUUIDs []string) ([]int64, error) {
	ids := make([]int64, 0, len(rawUUIDs))
	for _, raw := range rawUUIDs {
		norm := domain.NormalizeUUID(raw)
		if norm == "" {
			continue
		}
		item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, norm)
		if err != nil {
			return nil, err
		}
		ids = append(ids, item.ID)
	}
	return ids, nil
}

func extractIDsFromRequest(c echo.Context) []string {
	var rawUUIDs []string
	for _, key := range []string{"Ids", "ids", "EntryIds", "entryIds"} {
		if q := strings.TrimSpace(c.QueryParam(key)); q != "" {
			rawUUIDs = append(rawUUIDs, splitNonEmpty(q, ",")...)
		}
	}
	if c.Request().ContentLength != 0 {
		var body itemIDsRequest
		if err := c.Bind(&body); err == nil {
			rawUUIDs = append(rawUUIDs, body.Ids...)
			rawUUIDs = append(rawUUIDs, body.EntryIds...)
		}
	}
	return rawUUIDs
}
