package httpserver

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"xhs-pool/internal/account"

	"github.com/gin-gonic/gin"
)

type startAccountSyncRequest struct {
	AccountID string `json:"account_id"`
}

func (s *Server) startAccountSync(c *gin.Context) {
	var req startAccountSyncRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	job, err := s.accountSync.Start(
		c.Request.Context(),
		currentOpenID(c),
		strings.TrimSpace(req.AccountID),
	)
	if err != nil {
		switch {
		case errors.Is(err, account.ErrSyncRunning):
			if job.ID != "" {
				failWithData(c, http.StatusConflict, "正在同步，请等待当前任务完成", gin.H{"job": job})
			} else {
				fail(c, http.StatusConflict, "正在同步其他账号，请稍后再试")
			}
		case errors.Is(err, account.ErrNoSyncAccounts):
			fail(c, http.StatusBadRequest, "没有可同步的账号")
		case errors.Is(err, account.ErrAlreadySyncedToday):
			fail(c, http.StatusConflict, "当天已同步过了，明天再来吧")
		case errors.Is(err, account.ErrNotFound):
			fail(c, http.StatusNotFound, "账号不存在")
		default:
			log.Printf("[xhs-pool] start account sync: %v", err)
			fail(c, http.StatusInternalServerError, "启动同步失败")
		}
		return
	}
	ok(c, job)
}

func (s *Server) getAccountSync(c *gin.Context) {
	job := s.accountSync.Current(currentOpenID(c))
	ok(c, gin.H{"job": job})
}
