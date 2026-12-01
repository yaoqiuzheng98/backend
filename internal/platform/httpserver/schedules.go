package httpserver

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) listSchedules(c *gin.Context) {
	result, err := s.schedules.List(c.Request.Context(), currentOpenID(c))
	if err != nil {
		log.Printf("[xhs-pool] list schedules: %v", err)
		fail(c, http.StatusInternalServerError, "加载日程失败")
		return
	}
	ok(c, result)
}
