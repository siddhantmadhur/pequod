package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/siddhantmadhur/pequod/internal/domain"
)

type ErrorResponse struct {
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
}

func HandleError(c echo.Context, err error) error {
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, domain.ErrInvalidCredentials):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: "Password does not match or there was an error",
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrPasswordTooShort), errors.Is(err, domain.ErrPasswordTooLong):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: err.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrInvalidUsername):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: err.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrInvalidInput):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: "Invalid input provided",
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrInvalidInvite):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: domain.ErrInvalidInvite.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrOAuthProviderDisabled):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Message: domain.ErrOAuthProviderDisabled.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrUnauthorized):
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Message: "You are not authorized",
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrAppPasswordRevoked):
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Message: domain.ErrAppPasswordRevoked.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrWizardAlreadyDone):
		return c.JSON(http.StatusUnauthorized, map[string]string{
			"message": domain.ErrWizardAlreadyDone.Error(),
			"msg":     "Server is already setup and you no longer have access to this feature",
		})
	case errors.Is(err, domain.ErrForbidden):
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Message: "You do not have permission to perform this action",
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrAccountDisabled):
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Message: domain.ErrAccountDisabled.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrAccountPendingApproval):
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Message: domain.ErrAccountPendingApproval.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrTranscodingForbidden):
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Message: domain.ErrTranscodingForbidden.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrSessionNotFound):
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Message: "Requested resource not found",
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrUserAlreadyExists), errors.Is(err, domain.ErrSessionAlreadyEnded):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Message: err.Error(),
			Error:   err.Error(),
		})
	case errors.Is(err, domain.ErrInviteExpired):
		return c.JSON(http.StatusGone, ErrorResponse{
			Message: domain.ErrInviteExpired.Error(),
			Error:   err.Error(),
		})
	default:
		return c.JSON(http.StatusInternalServerError, ErrorResponse{
			Message: "Internal server error",
			Error:   err.Error(),
		})
	}
}

func parseIDParam(c echo.Context, param string) (int64, error) {
	raw := strings.TrimSpace(c.Param(param))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, domain.ErrInvalidInput
	}
	return id, nil
}

func parseQueryInt(c echo.Context, key string, defaultVal int) int {
	raw := strings.TrimSpace(c.QueryParam(key))
	if raw == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return defaultVal
	}
	return v
}

func parseQueryInt64Ptr(c echo.Context, key string) (*int64, error) {
	raw := strings.TrimSpace(c.QueryParam(key))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return nil, domain.ErrInvalidInput
	}
	return &v, nil
}

func parseQueryBoolPtr(c echo.Context, key string) (*bool, error) {
	raw := strings.TrimSpace(c.QueryParam(key))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, domain.ErrInvalidInput
	}
	return &v, nil
}
