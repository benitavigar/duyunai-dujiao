package traffichttp

import "github.com/gin-gonic/gin"

func RegisterPublicRoutes(public gin.IRoutes, handler *Handler) {
	public.POST("/traffic/page-view", handler.TrackPageView)
}
