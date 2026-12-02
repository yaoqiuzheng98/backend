package httpserver

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"xhs-pool/internal/account"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var userIDPattern = regexp.MustCompile(`^[0-9a-f]{24}$`)

type searchAccountsRequest struct {
	RedID string `json:"red_id"`
}

type importAccountRequest struct {
	UserID string `json:"user_id"`
	RedID  string `json:"red_id"`
}

func (s *Server) getAvatar(c *gin.Context) {
	id, err := bson.ObjectIDFromHex(c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, "头像不存在")
		return
	}
	avatar, err := s.accounts.GetAvatar(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, account.ErrAvatarNotFound) {
			fail(c, http.StatusNotFound, "头像不存在")
			return
		}
		log.Printf("[xhs-pool] get avatar %s: %v", id.Hex(), err)
		fail(c, http.StatusInternalServerError, "加载头像失败")
		return
	}
	c.Header("Cache-Control", "public, max-age=604800")
	c.Data(http.StatusOK, avatar.ContentType, avatar.Data)
}

func (s *Server) getAccount(c *gin.Context) {
	accountItem, err := s.accounts.Get(c.Request.Context(), currentOpenID(c), c.Param("id"))
	if err != nil {
		if errors.Is(err, account.ErrNotFound) {
			fail(c, http.StatusNotFound, "账号不存在")
			return
		}
		log.Printf("[xhs-pool] get account %q: %v", c.Param("id"), err)
		fail(c, http.StatusInternalServerError, "加载账号详情失败")
		return
	}
	ok(c, accountItem)
}

func (s *Server) updateAccount(c *gin.Context) {
	var input account.UpdateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	accountItem, err := s.accounts.Update(c.Request.Context(), currentOpenID(c), c.Param("id"), input)
	if err != nil {
		switch {
		case errors.Is(err, account.ErrNotFound):
			fail(c, http.StatusNotFound, "账号不存在")
		case errors.Is(err, account.ErrNameRequired):
			fail(c, http.StatusBadRequest, "账号名称不能为空")
		case errors.Is(err, account.ErrFieldTooLong):
			fail(c, http.StatusBadRequest, "资料内容过长")
		case errors.Is(err, account.ErrTooManyTags):
			fail(c, http.StatusBadRequest, "标签最多 10 个")
		default:
			log.Printf("[xhs-pool] update account %q: %v", c.Param("id"), err)
			fail(c, http.StatusInternalServerError, "保存账号资料失败")
		}
		return
	}
	ok(c, accountItem)
}

func (s *Server) deleteAccount(c *gin.Context) {
	objectID, err := bson.ObjectIDFromHex(c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, "账号不存在")
		return
	}
	owner := currentOpenID(c)
	id := objectID.Hex()

	// 先清理报名和日程，再删除账号；任一步失败都可以重试。
	if _, err := s.announcements.DeleteRegistrationsForAccount(c.Request.Context(), owner, id); err != nil {
		log.Printf("[xhs-pool] delete registrations for account %s: %v", id, err)
		fail(c, http.StatusInternalServerError, "删除账号失败")
		return
	}
	if err := s.accounts.Delete(c.Request.Context(), owner, id); err != nil {
		if errors.Is(err, account.ErrNotFound) {
			fail(c, http.StatusNotFound, "账号不存在")
			return
		}
		log.Printf("[xhs-pool] delete account %s: %v", id, err)
		fail(c, http.StatusInternalServerError, "删除账号失败")
		return
	}
	ok(c, gin.H{"id": id})
}

func (s *Server) listAccounts(c *gin.Context) {
	result, err := s.accounts.List(c.Request.Context(), currentOpenID(c), account.ListQuery{
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Status:   strings.TrimSpace(c.Query("status")),
		Page:     positiveInt(c.Query("page"), 1),
		PageSize: positiveInt(c.Query("page_size"), 20),
	})
	if err != nil {
		log.Printf("[xhs-pool] list accounts: %v", err)
		fail(c, http.StatusInternalServerError, "加载账号列表失败")
		return
	}
	ok(c, result)
}

func (s *Server) searchAccounts(c *gin.Context) {
	var req searchAccountsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	redID, valid := normalizeRedID(req.RedID)
	if !valid {
		fail(c, http.StatusBadRequest, "小红书号必填，且长度不能超过 64")
		return
	}

	items, err := s.accounts.Search(c.Request.Context(), redID)
	if err != nil {
		var upstream *account.UpstreamError
		if errors.As(err, &upstream) {
			log.Printf("[xhs-pool] search accounts %q: %v", redID, err)
			fail(c, http.StatusBadGateway, "小红书查询失败，请稍后重试")
			return
		}
		log.Printf("[xhs-pool] search accounts %q: %v", redID, err)
		fail(c, http.StatusInternalServerError, "搜索失败")
		return
	}

	log.Printf("[xhs-pool] search accounts %q: %d results", redID, len(items))
	ok(c, gin.H{
		"red_id": redID,
		"items":  items,
		"total":  len(items),
	})
}

func (s *Server) importAccount(c *gin.Context) {
	var req importAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	userID := strings.ToLower(strings.TrimSpace(req.UserID))
	redID, valid := normalizeRedID(req.RedID)
	if !valid {
		fail(c, http.StatusBadRequest, "小红书号必填，且长度不能超过 64")
		return
	}
	if !userIDPattern.MatchString(userID) {
		fail(c, http.StatusBadRequest, "user_id 应为 24 位十六进制")
		return
	}

	acc, err := s.accounts.Import(c.Request.Context(), currentOpenID(c), userID, redID)
	if err != nil {
		var duplicate *account.AlreadyImportedError
		switch {
		case errors.As(err, &duplicate):
			data := gin.H{}
			if duplicate.AccountID != "" {
				data["account_id"] = duplicate.AccountID
			}
			failWithData(c, http.StatusConflict, "账号已导入", data)
		case errors.Is(err, account.ErrNotFound):
			fail(c, http.StatusNotFound, "未找到该账号，请重新搜索")
		default:
			var upstream *account.UpstreamError
			if errors.As(err, &upstream) {
				log.Printf("[xhs-pool] import account red_id=%q user_id=%q: %v", redID, userID, err)
				fail(c, http.StatusBadGateway, "小红书查询失败，请稍后重试")
				return
			}
			log.Printf("[xhs-pool] import account red_id=%q user_id=%q: %v", redID, userID, err)
			fail(c, http.StatusInternalServerError, "导入失败")
		}
		return
	}

	ok(c, acc)
}

func normalizeRedID(input string) (string, bool) {
	id := strings.TrimSpace(input)
	if id == "" || utf8.RuneCountInString(id) > 64 {
		return "", false
	}
	return id, true
}

func positiveInt(raw string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
