package jellyfin

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/middleware"
	"github.com/siddhantmadhur/pequod/internal/repository"
)

type itemsHandler struct {
	deps HandlerDeps
}

func newItemsHandler(deps HandlerDeps) *itemsHandler {
	return &itemsHandler{deps: deps}
}

func (h *itemsHandler) GetUserViews(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	libs, err := h.deps.LibraryService.GetLibraries(c.Request().Context(), user)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	items := make([]BaseItemDto, 0, len(libs))
	for _, lib := range libs {
		items = append(items, mapLibraryToViewDto(lib, serverID))
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            items,
		TotalRecordCount: len(items),
		StartIndex:       0,
	})
}

func (h *itemsHandler) GetVirtualFolders(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, []VirtualFolderInfo{})
	}

	libs, err := h.deps.LibraryService.GetLibraries(c.Request().Context(), user)
	if err != nil {
		return handleServiceError(c, err)
	}

	out := make([]VirtualFolderInfo, 0, len(libs))
	for _, lib := range libs {
		id := domain.NormalizeUUID(lib.UUID)
		out = append(out, VirtualFolderInfo{
			Name:               lib.Name,
			Locations:          []string{lib.DevicePath},
			CollectionType:     jellyfinCollectionType(lib.MediaType),
			LibraryOptions:     LibraryOptions{EnableRealtimeMonitor: lib.ScanEnabled},
			ItemId:             id,
			PrimaryImageItemId: id,
			RefreshStatus:      "Idle",
		})
	}
	return c.JSON(http.StatusOK, out)
}

func (h *itemsHandler) RefreshLibraries(c echo.Context) error {
	if h.deps.LibraryService == nil {
		return c.NoContent(http.StatusNoContent)
	}
	ctx := c.Request().Context()
	if libUUID := domain.NormalizeUUID(c.QueryParam("libraryId")); libUUID != "" {
		lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, middleware.JellyfinUser(c), libUUID)
		if err != nil {
			return handleServiceError(c, err)
		}
		if err := h.deps.LibraryService.TriggerScan(ctx, lib.ID); err != nil {
			return handleServiceError(c, err)
		}
		return c.NoContent(http.StatusNoContent)
	}

	libs, err := h.deps.LibraryService.GetAllLibraries(ctx)
	if err != nil {
		return handleServiceError(c, err)
	}
	for _, lib := range libs {
		_ = h.deps.LibraryService.TriggerScan(ctx, lib.ID)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *itemsHandler) GetItems(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	startIndex := parseIntQuery(c, "StartIndex", 0)
	if startIndex < 0 {
		startIndex = 0
	}
	limit := parseIntQuery(c, "Limit", 0)

	// Handle direct Ids lookup
	if idsParam := strings.TrimSpace(c.QueryParam("Ids")); idsParam != "" {
		rawIDs := splitNonEmpty(idsParam, ",")
		dtos := make([]BaseItemDto, 0, len(rawIDs))
		for _, raw := range rawIDs {
			uid := domain.NormalizeUUID(raw)
			if uid == "" {
				continue
			}
			if item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, uid); err == nil && item != nil {
				dtos = append(dtos, mapMediaItemToDto(*item, serverID, user, token))
			}
		}
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
			Items:            dtos,
			TotalRecordCount: len(dtos),
			StartIndex:       0,
		})
	}

	includeTypesRaw := splitNonEmpty(c.QueryParam("IncludeItemTypes"), ",")
	if len(includeTypesRaw) == 1 && strings.EqualFold(includeTypesRaw[0], "BoxSet") {
		cols, err := h.deps.LibraryService.ListCollections(ctx)
		if err != nil {
			return handleServiceError(c, err)
		}
		dtos := make([]BaseItemDto, 0, len(cols))
		for _, col := range cols {
			dtos = append(dtos, mapCollectionToDto(col, serverID))
		}
		paged, total := paginateSlice(dtos, startIndex, limit)
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
			Items:            paged,
			TotalRecordCount: total,
			StartIndex:       startIndex,
		})
	}
	if len(includeTypesRaw) == 1 && strings.EqualFold(includeTypesRaw[0], "Playlist") {
		pls, err := h.deps.LibraryService.ListPlaylists(ctx, user)
		if err != nil {
			return handleServiceError(c, err)
		}
		dtos := make([]BaseItemDto, 0, len(pls))
		for _, pl := range pls {
			dtos = append(dtos, mapPlaylistToDto(pl, serverID))
		}
		paged, total := paginateSlice(dtos, startIndex, limit)
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
			Items:            paged,
			TotalRecordCount: total,
			StartIndex:       startIndex,
		})
	}

	filter := repository.ItemFilter{
		UserID:     user.ID,
		Recursive:  parseBoolQuery(c, "Recursive"),
		SearchTerm: strings.TrimSpace(c.QueryParam("SearchTerm")),
		SortBy:     mapJellyfinSortBy(c.QueryParam("SortBy")),
		SortOrder:  mapJellyfinSortOrder(c.QueryParam("SortOrder")),
		Offset:     startIndex,
		Limit:      limit,
	}

	// Map IncludeItemTypes / ExcludeItemTypes
	for _, jt := range includeTypesRaw {
		if mt, ok := mediaTypeFromJellyfinType(jt); ok {
			if !slices.Contains(filter.MediaTypes, mt) {
				filter.MediaTypes = append(filter.MediaTypes, mt)
			}
		}
	}
	if excludeRaw := splitNonEmpty(c.QueryParam("ExcludeItemTypes"), ","); len(excludeRaw) > 0 {
		var excluded []string
		for _, jt := range excludeRaw {
			if mt, ok := mediaTypeFromJellyfinType(jt); ok {
				excluded = append(excluded, mt)
			}
		}
		if len(excluded) > 0 {
			base := filter.MediaTypes
			if len(base) == 0 {
				base = []string{domain.MediaTypeMovie, domain.MediaTypeSeries, domain.MediaTypeSeason, domain.MediaTypeEpisode}
			}
			var filtered []string
			for _, mt := range base {
				if !slices.Contains(excluded, mt) {
					filtered = append(filtered, mt)
				}
			}
			filter.MediaTypes = filtered
		}
	}

	// Genres (Jellyfin uses | or ,)
	if genresParam := strings.TrimSpace(c.QueryParam("Genres")); genresParam != "" {
		if strings.Contains(genresParam, "|") {
			filter.Genres = splitNonEmpty(genresParam, "|")
		} else {
			filter.Genres = splitNonEmpty(genresParam, ",")
		}
	}

	// Filters=IsResumable,IsPlayed,IsUnplayed,IsFavorite
	for _, f := range splitNonEmpty(c.QueryParam("Filters"), ",") {
		switch strings.ToLower(f) {
		case "isresumable":
			b := true
			filter.IsResume = &b
		case "isplayed":
			b := true
			filter.IsPlayed = &b
		case "isunplayed":
			b := false
			filter.IsPlayed = &b
		case "isfavorite":
			b := true
			filter.IsFavorite = &b
		}
	}
	if hasQueryParam(c, "IsFavorite") {
		b := parseBoolQuery(c, "IsFavorite")
		filter.IsFavorite = &b
	}
	if hasQueryParam(c, "IsPlayed") {
		b := parseBoolQuery(c, "IsPlayed")
		filter.IsPlayed = &b
	}
	if hasQueryParam(c, "IsResumable") {
		b := parseBoolQuery(c, "IsResumable")
		filter.IsResume = &b
	}

	// ParentId resolution (Library -> Collection -> Playlist -> MediaItem)
	if parentRaw := strings.TrimSpace(c.QueryParam("ParentId")); parentRaw != "" {
		parentUUID := domain.NormalizeUUID(parentRaw)
		if parentUUID == "" {
			return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}, StartIndex: startIndex})
		}

		if lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, parentUUID); err == nil && lib != nil {
			filter.LibraryID = &lib.ID
		} else if col, colItems, colErr := h.deps.LibraryService.GetCollectionByUUID(ctx, user, parentUUID); colErr == nil && col != nil {
			dtos := make([]BaseItemDto, 0, len(colItems))
			for _, it := range colItems {
				dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
			}
			paged, total := paginateSlice(dtos, startIndex, limit)
			return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
				Items:            paged,
				TotalRecordCount: total,
				StartIndex:       startIndex,
			})
		} else if pl, plItems, plErr := h.deps.LibraryService.GetPlaylistByUUID(ctx, user, parentUUID); plErr == nil && pl != nil {
			dtos := make([]BaseItemDto, 0, len(plItems))
			for _, it := range plItems {
				dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
			}
			paged, total := paginateSlice(dtos, startIndex, limit)
			return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
				Items:            paged,
				TotalRecordCount: total,
				StartIndex:       startIndex,
			})
		} else if parentItem, itemErr := h.deps.LibraryService.GetItemByUUID(ctx, user, parentUUID); itemErr == nil && parentItem != nil {
			filter.ParentID = &parentItem.ID
		} else {
			if errors.Is(err, domain.ErrForbidden) || errors.Is(itemErr, domain.ErrForbidden) {
				return jellyfinError(c, http.StatusForbidden, "forbidden")
			}
			return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}, StartIndex: startIndex})
		}
	}

	items, total, err := h.deps.LibraryService.QueryItems(ctx, user, filter)
	if err != nil {
		return handleServiceError(c, err)
	}

	dtos := make([]BaseItemDto, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: int(total),
		StartIndex:       startIndex,
	})
}

func (h *itemsHandler) GetItem(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusNotFound, "item not found")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)

	item, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err == nil && item != nil {
		return c.JSON(http.StatusOK, mapMediaItemToDto(*item, serverID, user, token))
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return handleServiceError(c, err)
	}

	if lib, libErr := h.deps.LibraryService.GetLibraryByUUID(ctx, user, itemUUID); libErr == nil && lib != nil {
		return c.JSON(http.StatusOK, mapLibraryToViewDto(*lib, serverID))
	}
	if col, _, colErr := h.deps.LibraryService.GetCollectionByUUID(ctx, user, itemUUID); colErr == nil && col != nil {
		return c.JSON(http.StatusOK, mapCollectionToDto(*col, serverID))
	}
	if pl, _, plErr := h.deps.LibraryService.GetPlaylistByUUID(ctx, user, itemUUID); plErr == nil && pl != nil {
		return c.JSON(http.StatusOK, mapPlaylistToDto(*pl, serverID))
	}

	return jellyfinError(c, http.StatusNotFound, "item not found")
}

func (h *itemsHandler) GetLatest(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, []BaseItemDto{})
	}

	ctx := c.Request().Context()
	limit := parseIntQuery(c, "Limit", 20)
	if limit <= 0 {
		limit = 20
	}

	var libID *int64
	if parentRaw := strings.TrimSpace(c.QueryParam("ParentId")); parentRaw != "" {
		parentUUID := domain.NormalizeUUID(parentRaw)
		lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, parentUUID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return c.JSON(http.StatusOK, []BaseItemDto{})
			}
			return handleServiceError(c, err)
		}
		libID = &lib.ID
	}

	var items []domain.MediaItem
	var err error
	if includeRaw := splitNonEmpty(c.QueryParam("IncludeItemTypes"), ","); len(includeRaw) > 0 {
		var mediaTypes []string
		for _, jt := range includeRaw {
			if mt, ok := mediaTypeFromJellyfinType(jt); ok {
				mediaTypes = append(mediaTypes, mt)
			}
		}
		items, _, err = h.deps.LibraryService.QueryItems(ctx, user, repository.ItemFilter{
			LibraryID:  libID,
			MediaTypes: mediaTypes,
			SortBy:     "date_added",
			SortOrder:  "desc",
			Recursive:  true,
			Limit:      limit,
		})
	} else {
		items, err = h.deps.LibraryService.GetLatest(ctx, user, libID, limit)
	}
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	out := make([]BaseItemDto, 0, len(items))
	for _, it := range items {
		out = append(out, mapMediaItemToDto(it, serverID, user, token))
	}
	return c.JSON(http.StatusOK, out)
}

func (h *itemsHandler) GetResume(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if err := checkTargetUserParam(c, user); err != nil {
		return jellyfinError(c, http.StatusForbidden, "forbidden")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	startIndex := parseIntQuery(c, "StartIndex", 0)
	if startIndex < 0 {
		startIndex = 0
	}
	limit := parseIntQuery(c, "Limit", 20)
	if limit <= 0 {
		limit = 20
	}

	mediaTypes := []string{domain.MediaTypeMovie, domain.MediaTypeEpisode}
	if mtRaw := splitNonEmpty(c.QueryParam("MediaTypes"), ","); len(mtRaw) > 0 {
		var parsed []string
		for _, m := range mtRaw {
			if strings.EqualFold(m, "Video") {
				parsed = append(parsed, domain.MediaTypeMovie, domain.MediaTypeEpisode)
			} else if mt, ok := mediaTypeFromJellyfinType(m); ok {
				parsed = append(parsed, mt)
			}
		}
		if len(parsed) > 0 {
			mediaTypes = parsed
		}
	}
	if incRaw := splitNonEmpty(c.QueryParam("IncludeItemTypes"), ","); len(incRaw) > 0 {
		var parsed []string
		for _, jt := range incRaw {
			if mt, ok := mediaTypeFromJellyfinType(jt); ok {
				parsed = append(parsed, mt)
			}
		}
		if len(parsed) > 0 {
			mediaTypes = parsed
		}
	}

	var libID *int64
	if parentRaw := strings.TrimSpace(c.QueryParam("ParentId")); parentRaw != "" {
		if lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, domain.NormalizeUUID(parentRaw)); err == nil && lib != nil {
			libID = &lib.ID
		}
	}

	isResume := true
	items, total, err := h.deps.LibraryService.QueryItems(ctx, user, repository.ItemFilter{
		LibraryID:  libID,
		MediaTypes: mediaTypes,
		IsResume:   &isResume,
		Recursive:  true,
		Offset:     startIndex,
		Limit:      limit,
	})
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: int(total),
		StartIndex:       startIndex,
	})
}

func (h *itemsHandler) GetSeasons(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusNotFound, "series not found")
	}

	seriesUUID := domain.NormalizeUUID(c.Param("seriesId"))
	if seriesUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid series id")
	}

	ctx := c.Request().Context()
	series, err := h.deps.LibraryService.GetItemByUUID(ctx, user, seriesUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	seasons, err := h.deps.LibraryService.GetSeasons(ctx, user, series.ID)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, len(seasons))
	for _, s := range seasons {
		dtos = append(dtos, mapMediaItemToDto(s, serverID, user, token))
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: len(dtos),
		StartIndex:       0,
	})
}

func (h *itemsHandler) GetEpisodes(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return jellyfinError(c, http.StatusNotFound, "series not found")
	}

	seriesUUID := domain.NormalizeUUID(c.Param("seriesId"))
	if seriesUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid series id")
	}

	ctx := c.Request().Context()
	series, err := h.deps.LibraryService.GetItemByUUID(ctx, user, seriesUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	var seasonNum *int
	if seasonParam := strings.TrimSpace(c.QueryParam("Season")); seasonParam != "" {
		if n, err := strconv.Atoi(seasonParam); err == nil {
			seasonNum = &n
		}
	} else if seasonIDParam := domain.NormalizeUUID(c.QueryParam("SeasonId")); seasonIDParam != "" {
		seasonItem, err := h.deps.LibraryService.GetItemByUUID(ctx, user, seasonIDParam)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
			}
			return handleServiceError(c, err)
		}
		n := seasonItem.SeasonNumber
		seasonNum = &n
	}

	episodes, err := h.deps.LibraryService.GetEpisodes(ctx, user, series.ID, seasonNum)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, len(episodes))
	for _, ep := range episodes {
		dtos = append(dtos, mapMediaItemToDto(ep, serverID, user, token))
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

func (h *itemsHandler) GetNextUp(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	limit := parseIntQuery(c, "Limit", 20)
	if limit <= 0 {
		limit = 20
	}

	var seriesIDPtr *int64
	if seriesParam := domain.NormalizeUUID(c.QueryParam("SeriesId")); seriesParam != "" {
		series, err := h.deps.LibraryService.GetItemByUUID(ctx, user, seriesParam)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
			}
			return handleServiceError(c, err)
		}
		seriesIDPtr = &series.ID
	}

	items, err := h.deps.LibraryService.GetNextUp(ctx, user, seriesIDPtr, limit)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: len(dtos),
		StartIndex:       0,
	})
}

func (h *itemsHandler) GetSimilar(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	target, err := h.deps.LibraryService.GetItemByUUID(ctx, user, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	limit := parseIntQuery(c, "Limit", 12)
	if limit <= 0 {
		limit = 12
	}

	filter := repository.ItemFilter{
		MediaTypes: []string{target.MediaType},
		Genres:     target.Genres,
		Recursive:  true,
		Limit:      limit + 1,
	}
	items, _, err := h.deps.LibraryService.QueryItems(ctx, user, filter)
	if err != nil {
		return handleServiceError(c, err)
	}

	if len(items) <= 1 && len(target.Genres) > 0 {
		filter.Genres = nil
		items, _, err = h.deps.LibraryService.QueryItems(ctx, user, filter)
		if err != nil {
			return handleServiceError(c, err)
		}
	}

	serverID := serverIDFromDeps(h.deps)
	token := middleware.JellyfinToken(c)
	dtos := make([]BaseItemDto, 0, limit)
	for _, it := range items {
		if it.ID == target.ID {
			continue
		}
		dtos = append(dtos, mapMediaItemToDto(it, serverID, user, token))
		if len(dtos) >= limit {
			break
		}
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: len(dtos),
		StartIndex:       0,
	})
}

func (h *itemsHandler) GetSearchHints(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, SearchHintResult{SearchHints: []SearchHint{}})
	}

	ctx := c.Request().Context()
	searchTerm := strings.TrimSpace(c.QueryParam("SearchTerm"))
	limit := parseIntQuery(c, "Limit", 20)
	if limit <= 0 {
		limit = 20
	}

	var mediaTypes []string
	for _, jt := range splitNonEmpty(c.QueryParam("IncludeItemTypes"), ",") {
		if mt, ok := mediaTypeFromJellyfinType(jt); ok {
			mediaTypes = append(mediaTypes, mt)
		}
	}

	var libID *int64
	if parentRaw := domain.NormalizeUUID(c.QueryParam("ParentId")); parentRaw != "" {
		if lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, parentRaw); err == nil && lib != nil {
			libID = &lib.ID
		}
	}

	items, total, err := h.deps.LibraryService.QueryItems(ctx, user, repository.ItemFilter{
		LibraryID:  libID,
		MediaTypes: mediaTypes,
		SearchTerm: searchTerm,
		Recursive:  true,
		Limit:      limit,
	})
	if err != nil {
		return handleServiceError(c, err)
	}

	hints := make([]SearchHint, 0, len(items))
	for _, it := range items {
		id := domain.NormalizeUUID(it.UUID)
		isFolder := it.MediaType == domain.MediaTypeSeries || it.MediaType == domain.MediaTypeSeason
		mt := "Video"
		if isFolder {
			mt = ""
		}
		var primaryTag, thumbTag, backdropTag string
		for _, art := range it.Artwork {
			switch strings.ToLower(art.ArtworkType) {
			case domain.ArtworkTypePrimary:
				primaryTag = art.Tag
			case domain.ArtworkTypeThumb:
				thumbTag = art.Tag
			case domain.ArtworkTypeBackdrop:
				if backdropTag == "" {
					backdropTag = art.Tag
				}
			}
		}
		if primaryTag == "" {
			primaryTag = thumbTag
		}
		var idxNum, parentIdxNum *int
		if it.MediaType == domain.MediaTypeSeason {
			v := it.SeasonNumber
			idxNum = &v
		} else if it.MediaType == domain.MediaTypeEpisode {
			ep := it.EpisodeNumber
			sn := it.SeasonNumber
			idxNum = &ep
			parentIdxNum = &sn
		}
		hints = append(hints, SearchHint{
			ItemId:            id,
			Id:                id,
			Name:              it.Title,
			Type:              jellyfinTypeFromMediaType(it.MediaType),
			MediaType:         mt,
			ProductionYear:    it.Year,
			PrimaryImageTag:   primaryTag,
			ThumbImageTag:     thumbTag,
			BackdropImageTag:  backdropTag,
			RunTimeTicks:      it.RuntimeTicks,
			IsFolder:          isFolder,
			Series:            it.SeriesName,
			SeriesId:          domain.NormalizeUUID(it.SeriesUUID),
			IndexNumber:       idxNum,
			ParentIndexNumber: parentIdxNum,
			MatchedTerm:       searchTerm,
			Genres:            it.Genres,
		})
	}
	return c.JSON(http.StatusOK, SearchHintResult{
		SearchHints:      hints,
		TotalRecordCount: int(total),
	})
}

func (h *itemsHandler) GetGenres(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	var libID *int64
	if parentRaw := domain.NormalizeUUID(c.QueryParam("ParentId")); parentRaw != "" {
		if lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, parentRaw); err == nil && lib != nil {
			libID = &lib.ID
		}
	}

	genres, err := h.deps.LibraryService.GetGenres(ctx, user, libID)
	if err != nil {
		return handleServiceError(c, err)
	}

	serverID := serverIDFromDeps(h.deps)
	dtos := make([]BaseItemDto, 0, len(genres))
	for _, g := range genres {
		id := deterministicUUID("genre:" + strings.ToLower(g))
		dtos = append(dtos, BaseItemDto{
			Name:              g,
			ServerId:          serverID,
			Id:                id,
			SortName:          strings.ToLower(g),
			Type:              "Genre",
			IsFolder:          true,
			PlayAccess:        "Full",
			ImageTags:         map[string]string{},
			BackdropImageTags: []string{},
		})
	}
	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            dtos,
		TotalRecordCount: len(dtos),
		StartIndex:       0,
	})
}

func (h *itemsHandler) GetPersons(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{Items: []BaseItemDto{}})
	}

	ctx := c.Request().Context()
	items, _, err := h.deps.LibraryService.QueryItems(ctx, user, repository.ItemFilter{
		MediaTypes: []string{domain.MediaTypeMovie, domain.MediaTypeSeries},
		Recursive:  true,
	})
	if err != nil {
		return handleServiceError(c, err)
	}

	searchTerm := strings.ToLower(strings.TrimSpace(c.QueryParam("SearchTerm")))
	personTypes := splitNonEmpty(c.QueryParam("PersonTypes"), ",")

	seen := make(map[string]BaseItemDto)
	serverID := serverIDFromDeps(h.deps)
	for _, it := range items {
		for _, p := range it.People {
			if strings.TrimSpace(p.Name) == "" {
				continue
			}
			if searchTerm != "" && !strings.Contains(strings.ToLower(p.Name), searchTerm) {
				continue
			}
			if len(personTypes) > 0 && !containsFold(personTypes, p.Type) {
				continue
			}
			key := strings.ToLower(p.Name)
			if _, exists := seen[key]; !exists {
				seen[key] = BaseItemDto{
					Name:              p.Name,
					ServerId:          serverID,
					Id:                deterministicUUID("person:" + key),
					SortName:          key,
					Type:              "Person",
					IsFolder:          false,
					PlayAccess:        "Full",
					ImageTags:         map[string]string{},
					BackdropImageTags: []string{},
				}
			}
		}
	}

	dtos := make([]BaseItemDto, 0, len(seen))
	for _, dto := range seen {
		dtos = append(dtos, dto)
	}
	sort.Slice(dtos, func(i, j int) bool {
		return dtos[i].SortName < dtos[j].SortName
	})

	startIndex := parseIntQuery(c, "StartIndex", 0)
	limit := parseIntQuery(c, "Limit", 0)
	paged, total := paginateSlice(dtos, startIndex, limit)

	return c.JSON(http.StatusOK, QueryResult[BaseItemDto]{
		Items:            paged,
		TotalRecordCount: total,
		StartIndex:       startIndex,
	})
}

func (h *itemsHandler) GetFilters(c echo.Context) error {
	user := middleware.JellyfinUser(c)
	if user == nil {
		return jellyfinError(c, http.StatusUnauthorized, "unauthorized")
	}
	if h.deps.LibraryService == nil {
		return c.JSON(http.StatusOK, map[string]any{
			"Genres":          []string{},
			"Tags":            []string{},
			"OfficialRatings": []string{},
			"Years":           []int{},
		})
	}

	ctx := c.Request().Context()
	var libID *int64
	if parentRaw := domain.NormalizeUUID(c.QueryParam("ParentId")); parentRaw != "" {
		if lib, err := h.deps.LibraryService.GetLibraryByUUID(ctx, user, parentRaw); err == nil && lib != nil {
			libID = &lib.ID
		}
	}

	genres, err := h.deps.LibraryService.GetGenres(ctx, user, libID)
	if err != nil {
		return handleServiceError(c, err)
	}
	if genres == nil {
		genres = []string{}
	}

	items, _, err := h.deps.LibraryService.QueryItems(ctx, user, repository.ItemFilter{
		LibraryID: libID,
		Recursive: true,
	})
	if err != nil {
		return handleServiceError(c, err)
	}

	yearSet := make(map[int]struct{})
	ratingSet := make(map[string]struct{})
	for _, it := range items {
		if it.Year > 0 {
			yearSet[it.Year] = struct{}{}
		}
		if strings.TrimSpace(it.OfficialRating) != "" {
			ratingSet[it.OfficialRating] = struct{}{}
		}
	}
	years := make([]int, 0, len(yearSet))
	for y := range yearSet {
		years = append(years, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(years)))

	ratings := make([]string, 0, len(ratingSet))
	for r := range ratingSet {
		ratings = append(ratings, r)
	}
	sort.Strings(ratings)

	return c.JSON(http.StatusOK, map[string]any{
		"Genres":          genres,
		"Tags":            []string{},
		"OfficialRatings": ratings,
		"Years":           years,
	})
}

func checkTargetUserParam(c echo.Context, currentUser *domain.User) error {
	target := domain.NormalizeUUID(c.Param("userId"))
	if target == "" {
		return nil
	}
	if target == domain.NormalizeUUID(currentUser.UUID) || currentUser.IsAdmin() {
		return nil
	}
	return domain.ErrForbidden
}

func mapJellyfinSortBy(raw string) string {
	first := strings.TrimSpace(strings.Split(raw, ",")[0])
	switch strings.ToLower(first) {
	case "datecreated", "date_added", "datelastcontentadded":
		return "date_added"
	case "premieredate", "productionyear", "release_date":
		return "release_date"
	case "communityrating", "criticrating", "rating":
		return "rating"
	case "random":
		return "random"
	case "indexnumber", "parentindexnumber", "episode":
		return "episode"
	case "sortname", "name", "title":
		return "title"
	default:
		return ""
	}
}

func mapJellyfinSortOrder(raw string) string {
	first := strings.TrimSpace(strings.Split(raw, ",")[0])
	switch strings.ToLower(first) {
	case "descending", "desc":
		return "desc"
	case "ascending", "asc":
		return "asc"
	default:
		return ""
	}
}

func splitNonEmpty(s string, sep string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseIntQuery(c echo.Context, key string, def int) int {
	for k, vals := range c.QueryParams() {
		if strings.EqualFold(k, key) && len(vals) > 0 {
			if v, err := strconv.Atoi(strings.TrimSpace(vals[0])); err == nil {
				return v
			}
		}
	}
	return def
}

func parseInt64Query(c echo.Context, key string, def int64) int64 {
	for k, vals := range c.QueryParams() {
		if strings.EqualFold(k, key) && len(vals) > 0 {
			if v, err := strconv.ParseInt(strings.TrimSpace(vals[0]), 10, 64); err == nil {
				return v
			}
		}
	}
	return def
}

func parseBoolQuery(c echo.Context, key string) bool {
	for k, vals := range c.QueryParams() {
		if strings.EqualFold(k, key) && len(vals) > 0 {
			v := strings.ToLower(strings.TrimSpace(vals[0]))
			return v == "true" || v == "1" || v == "yes"
		}
	}
	return false
}

func hasQueryParam(c echo.Context, key string) bool {
	for k := range c.QueryParams() {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

func containsFold(slice []string, target string) bool {
	for _, s := range slice {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func paginateSlice[T any](items []T, startIndex, limit int) ([]T, int) {
	total := len(items)
	if startIndex < 0 {
		startIndex = 0
	}
	if startIndex >= total {
		return []T{}, total
	}
	end := total
	if limit > 0 && startIndex+limit < end {
		end = startIndex + limit
	}
	return items[startIndex:end], total
}
