package httpserver

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"xhs-pool/internal/account"
	"xhs-pool/internal/announcement"
	"xhs-pool/internal/collector"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type matchedAccount struct {
	account.PublicAccount
	Registered         bool       `json:"registered"`
	RegistrationStatus string     `json:"registration_status,omitempty"`
	ScheduledAt        *time.Time `json:"scheduled_at,omitempty"`
	Address            string     `json:"address,omitempty"`
}

type registerAnnouncementRequest struct {
	AccountID   string    `json:"account_id"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Address     string    `json:"address"`
}

func (s *Server) getAnnouncementImage(c *gin.Context) {
	id, err := bson.ObjectIDFromHex(c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, "图片不存在")
		return
	}
	image, err := s.announcements.GetImage(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, announcement.ErrImageNotFound) {
			fail(c, http.StatusNotFound, "图片不存在")
			return
		}
		log.Printf("[xhs-pool] get announcement image %s: %v", id.Hex(), err)
		fail(c, http.StatusInternalServerError, "加载图片失败")
		return
	}
	c.Header("Cache-Control", "public, max-age=604800")
	c.Data(http.StatusOK, image.ContentType, image.Data)
}

func (s *Server) listAnnouncements(c *gin.Context) {
	status := strings.ToLower(strings.TrimSpace(c.Query("status")))
	switch status {
	case "", "all":
		status = ""
	case announcement.StatusUnregistered, announcement.StatusRegistered,
		announcement.StatusCompleted, announcement.StatusRemoved:
	default:
		fail(c, http.StatusBadRequest, "状态参数错误")
		return
	}

	visibility := strings.ToLower(strings.TrimSpace(c.Query("visibility")))
	switch visibility {
	case "", "all":
		visibility = ""
	case announcement.VisibilityPublic, announcement.VisibilityPrivate:
	default:
		fail(c, http.StatusBadRequest, "来源参数错误")
		return
	}

	sortBy := strings.ToLower(strings.TrimSpace(c.Query("sort")))
	switch sortBy {
	case "", "default":
		sortBy = ""
	case "budget_desc":
	default:
		fail(c, http.StatusBadRequest, "排序参数错误")
		return
	}

	contentFormat := strings.TrimSpace(c.Query("content_format"))
	if strings.EqualFold(contentFormat, "all") || contentFormat == "全部" {
		contentFormat = ""
	}
	category := strings.TrimSpace(c.Query("category"))
	if strings.EqualFold(category, "all") || category == "全部" {
		category = ""
	}
	region := strings.TrimSpace(c.Query("region"))
	if strings.EqualFold(region, "all") || region == "全部" || region == "全国" {
		region = ""
	}

	owner := currentOpenID(c)
	includeExpiredParam := strings.ToLower(strings.TrimSpace(c.Query("include_expired")))
	includeExpired := includeExpiredParam == "1" || includeExpiredParam == "true"

	matchableParam := strings.ToLower(strings.TrimSpace(c.Query("matchable")))
	matchable := matchableParam == "1" || matchableParam == "true"
	var matchAccounts []announcement.MatchAccount
	if matchable {
		accounts, err := s.accounts.ActiveForMatch(c.Request.Context(), owner)
		if err != nil {
			log.Printf("[xhs-pool] list active accounts for match: %v", err)
			fail(c, http.StatusInternalServerError, "加载账号池失败")
			return
		}
		matchAccounts = make([]announcement.MatchAccount, 0, len(accounts))
		for _, acc := range accounts {
			matchAccounts = append(matchAccounts, announcement.MatchAccount{
				Fans:     acc.Fans,
				Audience: acc.Audience,
				CityTier: acc.CityTier,
			})
		}
	}

	result, err := s.announcements.List(c.Request.Context(), owner, announcement.ListQuery{
		Keyword:        strings.TrimSpace(c.Query("keyword")),
		Status:         status,
		Visibility:     visibility,
		ContentFormat:  contentFormat,
		Category:       category,
		Region:         region,
		Sort:           sortBy,
		Matchable:      matchable,
		IncludeExpired: includeExpired,
		MatchAccounts:  matchAccounts,
		Page:           positiveInt(c.Query("page"), 1),
		PageSize:       positiveInt(c.Query("page_size"), 20),
	})
	if err != nil {
		log.Printf("[xhs-pool] list announcements: %v", err)
		fail(c, http.StatusInternalServerError, "加载通告列表失败")
		return
	}
	ok(c, result)
}

func (s *Server) getAnnouncementApplyLink(c *gin.Context) {
	owner := currentOpenID(c)
	source, externalID, err := s.announcements.SourceTarget(c.Request.Context(), owner, c.Param("id"))
	if err != nil {
		if errors.Is(err, announcement.ErrNotFound) {
			fail(c, http.StatusNotFound, "通告不存在")
			return
		}
		log.Printf("[xhs-pool] get announcement source %s: %v", c.Param("id"), err)
		fail(c, http.StatusInternalServerError, "加载通告失败")
		return
	}
	if source != announcement.SourceTungea || strings.TrimSpace(externalID) == "" || s.tungeaLink == nil {
		ok(c, gin.H{"available": false})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	link, err := s.tungeaLink.LinkDetail(ctx, externalID)
	if err != nil {
		log.Printf("[xhs-pool] tungea link detail %s: %v", externalID, err)
		ok(c, gin.H{"available": false})
		return
	}
	ok(c, gin.H{
		"available":  link.Available,
		"appid":      link.AppID,
		"path":       link.Path,
		"short_link": link.ShortLink,
	})
}

func (s *Server) getAnnouncement(c *gin.Context) {
	item, err := s.announcements.Get(c.Request.Context(), currentOpenID(c), c.Param("id"))
	if err != nil {
		if errors.Is(err, announcement.ErrNotFound) {
			fail(c, http.StatusNotFound, "通告不存在")
			return
		}
		log.Printf("[xhs-pool] get announcement %q: %v", c.Param("id"), err)
		fail(c, http.StatusInternalServerError, "加载通告详情失败")
		return
	}
	ok(c, item)
}

func (s *Server) matchAnnouncement(c *gin.Context) {
	item, err := s.announcements.Get(c.Request.Context(), currentOpenID(c), c.Param("id"))
	if err != nil {
		if errors.Is(err, announcement.ErrNotFound) {
			fail(c, http.StatusNotFound, "通告不存在")
			return
		}
		log.Printf("[xhs-pool] match announcement %q: %v", c.Param("id"), err)
		fail(c, http.StatusInternalServerError, "加载通告失败")
		return
	}
	if item.Status == announcement.StatusRemoved {
		fail(c, http.StatusConflict, "通告已移除")
		return
	}

	registrations, err := s.announcements.UserRegistrations(c.Request.Context(), currentOpenID(c), item.ID)
	if err != nil {
		log.Printf("[xhs-pool] list registrations for announcement %q: %v", item.ID, err)
		fail(c, http.StatusInternalServerError, "加载报名记录失败")
		return
	}

	result, err := s.accounts.Match(c.Request.Context(), currentOpenID(c), account.MatchQuery{
		Audience: item.Audience,
		CityTier: item.CityTier,
		FansMin:  item.FansMin,
		FansMax:  item.FansMax,
		Limit:    50,
	})
	if err != nil {
		log.Printf("[xhs-pool] match accounts for announcement %q: %v", item.ID, err)
		fail(c, http.StatusInternalServerError, "匹配账号失败")
		return
	}

	registered := make(map[string]announcement.Registration, len(registrations))
	for _, registration := range registrations {
		registered[registration.AccountID.Hex()] = registration
	}

	items := make([]matchedAccount, 0, len(result.Items))
	for _, matched := range result.Items {
		row := matchedAccount{PublicAccount: matched}
		if registration, ok := registered[matched.ID]; ok {
			scheduledAt := registration.ScheduledAt
			row.Registered = true
			row.RegistrationStatus = registration.Status
			row.ScheduledAt = &scheduledAt
			row.Address = registration.Address
		}
		items = append(items, row)
	}

	ok(c, gin.H{
		"announcement_id": item.ID,
		"items":           items,
		"total":           result.Total,
	})
}

func (s *Server) removeAnnouncement(c *gin.Context) {
	err := s.announcements.Remove(c.Request.Context(), currentOpenID(c), c.Param("id"))
	if err != nil {
		switch {
		case errors.Is(err, announcement.ErrNotFound):
			fail(c, http.StatusNotFound, "通告不存在")
		case errors.Is(err, announcement.ErrSharedCannotRemove):
			fail(c, http.StatusConflict, "共享通告不能移除")
		case errors.Is(err, announcement.ErrCannotRemove):
			fail(c, http.StatusConflict, "只有未报名的通告可以移除")
		default:
			log.Printf("[xhs-pool] remove announcement %q: %v", c.Param("id"), err)
			fail(c, http.StatusInternalServerError, "移除通告失败")
		}
		return
	}
	ok(c, gin.H{"id": c.Param("id"), "status": announcement.StatusRemoved})
}

func (s *Server) completeAnnouncement(c *gin.Context) {
	completed, err := s.announcements.Complete(c.Request.Context(), currentOpenID(c), c.Param("id"))
	if err != nil {
		switch {
		case errors.Is(err, announcement.ErrNotFound):
			fail(c, http.StatusNotFound, "通告不存在")
		case errors.Is(err, announcement.ErrCannotComplete):
			fail(c, http.StatusConflict, "只有已报名的通告可以标记完成")
		default:
			log.Printf("[xhs-pool] complete announcement %q: %v", c.Param("id"), err)
			fail(c, http.StatusInternalServerError, "标记完成失败")
		}
		return
	}
	ok(c, gin.H{
		"id":        c.Param("id"),
		"status":    announcement.StatusCompleted,
		"completed": completed,
	})
}

func (s *Server) registerAnnouncementAccount(c *gin.Context) {
	var req registerAnnouncementRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	accountID := strings.TrimSpace(req.AccountID)
	if _, err := bson.ObjectIDFromHex(accountID); err != nil {
		fail(c, http.StatusBadRequest, "account_id 格式错误")
		return
	}

	active, err := s.accounts.IsActive(c.Request.Context(), currentOpenID(c), accountID)
	if err != nil {
		log.Printf("[xhs-pool] check account %q: %v", accountID, err)
		fail(c, http.StatusInternalServerError, "校验账号失败")
		return
	}
	if !active {
		fail(c, http.StatusNotFound, "账号不存在或不可用")
		return
	}

	result, err := s.announcements.Register(c.Request.Context(), currentOpenID(c), c.Param("id"), accountID, req.ScheduledAt, req.Address)
	if err != nil {
		switch {
		case errors.Is(err, announcement.ErrNotFound):
			fail(c, http.StatusNotFound, "通告不存在")
		case errors.Is(err, announcement.ErrScheduleRequired):
			fail(c, http.StatusBadRequest, "请选择日期时间")
		case errors.Is(err, announcement.ErrAddressRequired):
			fail(c, http.StatusBadRequest, "请输入地址")
		case errors.Is(err, announcement.ErrAddressTooLong):
			fail(c, http.StatusBadRequest, "地址不能超过 200 字")
		case errors.Is(err, announcement.ErrAnnouncementRemoved):
			fail(c, http.StatusConflict, "通告已移除")
		case errors.Is(err, announcement.ErrRegistrationCompleted):
			fail(c, http.StatusConflict, "该账号已完成报名")
		default:
			log.Printf("[xhs-pool] register account %q for announcement %q: %v", accountID, c.Param("id"), err)
			fail(c, http.StatusInternalServerError, "标记报名失败")
		}
		return
	}
	ok(c, result)
}

func (s *Server) importAnnouncement(c *gin.Context) {
	var input announcement.ImportInput
	if err := c.ShouldBindJSON(&input); err != nil {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	item, err := s.announcements.Import(c.Request.Context(), currentOpenID(c), input)
	if err != nil {
		switch {
		case errors.Is(err, announcement.ErrContentRequired):
			fail(c, http.StatusBadRequest, "通告内容或链接必填")
		case errors.Is(err, announcement.ErrContentTooLong):
			fail(c, http.StatusBadRequest, "通告内容不能超过 20000 字")
		case errors.Is(err, announcement.ErrLinkTooLong):
			fail(c, http.StatusBadRequest, "通告链接过长")
		default:
			log.Printf("[xhs-pool] import announcement: %v", err)
			fail(c, http.StatusInternalServerError, "导入通告失败")
		}
		return
	}
	ok(c, item)
}

func (s *Server) collectAnnouncements(c *gin.Context) {
	var req collector.Request
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		fail(c, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if strings.TrimSpace(req.Provider) == "" {
		req.Provider = collector.CrabProviderName
	}
	if s.collector == nil {
		fail(c, http.StatusServiceUnavailable, "采集服务未配置")
		return
	}

	result, err := s.collector.Collect(c.Request.Context(), currentOpenID(c), req)
	if err != nil {
		switch {
		case errors.Is(err, collector.ErrProviderNotFound):
			fail(c, http.StatusBadRequest, "不支持的采集来源")
		case errors.Is(err, collector.ErrProviderDisabled):
			fail(c, http.StatusServiceUnavailable, "采集源未配置 token")
		case errors.Is(err, collector.ErrTokenInvalid):
			fail(c, http.StatusBadGateway, "采集 token 已失效，请更新")
		default:
			log.Printf("[xhs-pool] collect announcements: %v", err)
			if result.Fetched > 0 || result.Created > 0 {
				failWithData(c, http.StatusBadGateway, "部分通告采集失败", result)
			} else {
				fail(c, http.StatusBadGateway, "采集通告失败，请稍后重试")
			}
		}
		return
	}
	ok(c, result)
}
