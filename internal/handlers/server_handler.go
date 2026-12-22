package handlers

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
	"github.com/siddhantmadhur/pequod/internal/services"
)

type ServerHandler struct {
	authService    services.AuthService
	serverService  services.ServerService
	libraryService services.LibraryService
}

func NewServerHandler(authService services.AuthService, serverService services.ServerService, libraryService services.LibraryService) *ServerHandler {
	return &ServerHandler{
		authService:    authService,
		serverService:  serverService,
		libraryService: libraryService,
	}
}

func (h *ServerHandler) GetServerInformation(c echo.Context) error {
	info, err := h.serverService.GetServerInfo()
	if err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, info)
}

func (h *ServerHandler) GetPathFolders(c echo.Context) error {
	directory := c.QueryParam("directory")
	folders, err := h.libraryService.ListFolders(directory)
	if err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}
	if folders == nil {
		folders = []domain.FolderItem{}
	}
	return c.JSON(http.StatusOK, folders)
}

type WizardLibraryRequest struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	MediaType   string `json:"media_type"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

type WizardSetupRequest struct {
	Username string                `json:"username"`
	Password string                `json:"password"`
	Library  *WizardLibraryRequest `json:"library,omitempty"`
}

func (h *ServerHandler) WizardSetup(c echo.Context) error {
	if h.serverService.IsWizardCompleted() {
		return HandleError(c, domain.ErrWizardAlreadyDone)
	}

	var req WizardSetupRequest
	if err := c.Bind(&req); err != nil {
		return HandleError(c, domain.ErrInvalidInput)
	}

	ctx := c.Request().Context()
	user, err := h.authService.CreateUser(ctx, nil, req.Username, req.Password, domain.RoleAdmin, true)
	if err != nil {
		return HandleError(c, err)
	}

	var createdLib *domain.MediaLibrary
	if req.Library != nil && strings.TrimSpace(req.Library.Path) != "" {
		mediaType := strings.TrimSpace(req.Library.MediaType)
		if mediaType == "" {
			mediaType = strings.TrimSpace(req.Library.Type)
		}
		lib, err := h.libraryService.AddLibrary(ctx, user, req.Library.Name, req.Library.Path, mediaType, req.Library.Description)
		if err != nil {
			return HandleError(c, err)
		}
		createdLib = lib
	}

	tokens, err := h.authService.IssueTokensForUser(ctx, user, "web", "Browser", "Pequod Web", "1.0")
	if err != nil {
		return HandleError(c, err)
	}

	resp := map[string]interface{}{
		"user":   user,
		"tokens": tokens,
	}
	if createdLib != nil {
		resp["library"] = createdLib
	}
	return c.JSON(http.StatusCreated, resp)
}

func (h *ServerHandler) FinishWizard(c echo.Context) error {
	if err := h.serverService.FinishWizard(); err != nil {
		return HandleError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{
		"message": "Wizard completed",
	})
}
