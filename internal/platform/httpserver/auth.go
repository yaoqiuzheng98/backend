package httpserver

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"xhs-pool/internal/auth"

	"github.com/gin-gonic/gin"
)

const openIDContextKey = "openid"

type loginRequest struct {
	Code string `json:"code"`
}

func (s *Server) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	result, err := s.auth.Login(c.Request.Context(), req.Code)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCode):
			fail(c, http.StatusBadRequest, "登录凭证无效，请重新进入小程序")
		case errors.Is(err, auth.ErrNotConfigured):
			fail(c, http.StatusServiceUnavailable, "微信登录未配置")
		default:
			log.Printf("[xhs-pool] wechat login: %v", err)
			fail(c, http.StatusBadGateway, "微信登录失败，请稍后重试")
		}
		return
	}
	ok(c, result)
}

func (s *Server) logout(c *gin.Context) {
	if err := s.auth.Logout(c.Request.Context(), requestToken(c)); err != nil {
		log.Printf("[xhs-pool] logout: %v", err)
		fail(c, http.StatusInternalServerError, "退出登录失败")
		return
	}
	ok(c, gin.H{"logout": true})
}

func (s *Server) me(c *gin.Context) {
	ok(c, gin.H{"openid": currentOpenID(c)})
}

func (s *Server) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		openID, err := s.auth.Resolve(c.Request.Context(), requestToken(c))
		if err != nil {
			fail(c, http.StatusUnauthorized, "登录已过期，请重新进入小程序")
			c.Abort()
			return
		}
		c.Set(openIDContextKey, openID)
		c.Next()
	}
}

func currentOpenID(c *gin.Context) string {
	value, ok := c.Get(openIDContextKey)
	if !ok {
		return ""
	}
	openID, _ := value.(string)
	return openID
}

func requestToken(c *gin.Context) string {
	raw := strings.TrimSpace(c.GetHeader("X-Auth-Token"))
	if raw == "" {
		raw = strings.TrimSpace(c.GetHeader("Authorization"))
	}
	if strings.HasPrefix(strings.ToLower(raw), "bearer ") {
		return strings.TrimSpace(raw[7:])
	}
	return raw
}
