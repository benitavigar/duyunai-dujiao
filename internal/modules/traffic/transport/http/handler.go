package traffichttp

import (
	"errors"

	trafficapp "github.com/dujiao-next/internal/modules/traffic/application"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

type Tracker interface {
	TrackPageView(input trafficapp.TrackPageViewInput) error
}

type Handler struct {
	tracker Tracker
}

type trackPageViewRequest struct {
	VisitorID string `json:"visitor_id" binding:"required"`
}

func NewHandler(tracker Tracker) *Handler {
	return &Handler{tracker: tracker}
}

func (h *Handler) TrackPageView(c *gin.Context) {
	var req trackPageViewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if h == nil || h.tracker == nil {
		response.Success(c, gin.H{"ok": true})
		return
	}
	err := h.tracker.TrackPageView(trafficapp.TrackPageViewInput{
		VisitorID: req.VisitorID,
		SiteHost:  c.Request.Host,
	})
	if errors.Is(err, trafficapp.ErrVisitorIDInvalid) {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.save_failed", err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}
