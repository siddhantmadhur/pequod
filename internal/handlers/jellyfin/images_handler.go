package jellyfin

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
)

type imagesHandler struct {
	deps HandlerDeps
}

func newImagesHandler(deps HandlerDeps) *imagesHandler {
	return &imagesHandler{deps: deps}
}

func (h *imagesHandler) GetItemImage(c echo.Context) error {
	if h.deps.LibraryService == nil || h.deps.ImageService == nil {
		return jellyfinError(c, http.StatusNotFound, "image not found")
	}

	itemUUID := domain.NormalizeUUID(c.Param("itemId"))
	if itemUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid item id")
	}

	ctx := c.Request().Context()
	item, err := h.deps.LibraryService.GetItemByUUID(ctx, nil, itemUUID)
	if err != nil {
		return handleServiceError(c, err)
	}

	artType := mapJellyfinImageType(c.Param("imageType"))
	maxWidth := parseIntQuery(c, "maxWidth", 0)
	if maxWidth <= 0 {
		maxWidth = parseIntQuery(c, "fillWidth", 0)
	}
	if maxWidth <= 0 {
		maxWidth = parseIntQuery(c, "width", 0)
	}
	maxHeight := parseIntQuery(c, "maxHeight", 0)
	if maxHeight <= 0 {
		maxHeight = parseIntQuery(c, "fillHeight", 0)
	}
	if maxHeight <= 0 {
		maxHeight = parseIntQuery(c, "height", 0)
	}
	quality := parseIntQuery(c, "quality", 85)

	data, ct, etag, err := h.deps.ImageService.GetImage(ctx, item.ID, artType, maxWidth, maxHeight, quality)
	if err != nil {
		return handleServiceError(c, err)
	}

	if etag != "" {
		quotedETag := `"` + etag + `"`
		c.Response().Header().Set("ETag", quotedETag)
		if inm := strings.TrimSpace(c.Request().Header.Get("If-None-Match")); inm != "" {
			cleanInm := strings.Trim(inm, `"`)
			if cleanInm == etag || inm == quotedETag {
				return c.NoContent(http.StatusNotModified)
			}
		}
	}

	c.Response().Header().Set("Cache-Control", "public, max-age=86400")
	c.Response().Header().Set("Content-Type", ct)
	c.Response().Header().Set("Content-Length", fmt.Sprint(len(data)))

	if c.Request().Method == http.MethodHead {
		return c.NoContent(http.StatusOK)
	}
	return c.Blob(http.StatusOK, ct, data)
}

func (h *imagesHandler) GetUserPrimaryImage(c echo.Context) error {
	if h.deps.UserService == nil {
		return jellyfinError(c, http.StatusNotFound, "user image not found")
	}
	userUUID := domain.NormalizeUUID(c.Param("userId"))
	if userUUID == "" {
		return jellyfinError(c, http.StatusBadRequest, "invalid user id")
	}
	user, err := h.deps.UserService.GetByUUID(c.Request().Context(), userUUID)
	if err != nil {
		return handleServiceError(c, err)
	}
	if strings.TrimSpace(user.AvatarURL) == "" {
		return jellyfinError(c, http.StatusNotFound, "user avatar not found")
	}
	if strings.HasPrefix(user.AvatarURL, "http://") || strings.HasPrefix(user.AvatarURL, "https://") {
		return c.Redirect(http.StatusFound, user.AvatarURL)
	}
	return jellyfinError(c, http.StatusNotFound, "user avatar not found")
}

func mapJellyfinImageType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "primary", "art", "box", "boxrear", "disc":
		return domain.ArtworkTypePrimary
	case "backdrop":
		return domain.ArtworkTypeBackdrop
	case "thumb", "screenshot":
		return domain.ArtworkTypeThumb
	case "logo":
		return domain.ArtworkTypeLogo
	case "banner":
		return domain.ArtworkTypeBanner
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}
