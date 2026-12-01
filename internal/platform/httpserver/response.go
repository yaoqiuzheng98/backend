package httpserver

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func ok(c *gin.Context, data any) {
	c.JSON(http.StatusOK, gin.H{
		"code": 0,
		"msg":  "ok",
		"data": data,
	})
}

func fail(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{
		"code": 1,
		"msg":  msg,
	})
}

func failWithData(c *gin.Context, status int, msg string, data any) {
	c.JSON(status, gin.H{
		"code": 1,
		"msg":  msg,
		"data": data,
	})
}
