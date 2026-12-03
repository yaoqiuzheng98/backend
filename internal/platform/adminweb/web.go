// Package adminweb 后台管理页模板与静态资源（服务端渲染）。
package adminweb

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/v2/bson"
)

//go:embed templates static
var FS embed.FS

type Page struct {
	Title string
	Path  string
	Admin string
	CSRF  string
	Flash string
	Data  any
}

func funcMap() template.FuncMap {
	return template.FuncMap{
		"date": func(value any) string {
			switch v := value.(type) {
			case time.Time:
				if v.IsZero() {
					return "-"
				}
				return v.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02 15:04")
			case *time.Time:
				if v == nil || v.IsZero() {
					return "-"
				}
				return v.In(time.FixedZone("Asia/Shanghai", 8*60*60)).Format("2006-01-02 15:04")
			default:
				return "-"
			}
		},
		"hex": func(value any) string {
			if id, ok := value.(bson.ObjectID); ok {
				return id.Hex()
			}
			return fmt.Sprintf("%v", value)
		},
		"joinInts": func(values []int, sep string) string {
			parts := make([]string, 0, len(values))
			for _, value := range values {
				parts = append(parts, strconv.Itoa(value))
			}
			return strings.Join(parts, sep)
		},
		"default": func(value, fallback string) string {
			if strings.TrimSpace(value) == "" {
				return fallback
			}
			return value
		},
		"sourceLabel": func(value string) string {
			switch value {
			case "crab":
				return "螃蟹通告"
			case "tungea":
				return "探鲸通告"
			case "bowl":
				return "一碗通告"
			case "text":
				return "文本导入"
			case "link":
				return "链接导入"
			default:
				return value
			}
		},
		"statusLabel": func(value string) string {
			switch value {
			case "unregistered":
				return "未报名"
			case "registered":
				return "已报名"
			case "completed":
				return "已完成"
			case "removed":
				return "已移除"
			default:
				return value
			}
		},
		"statusClass": func(value string) string {
			switch value {
			case "unregistered":
				return "text-bg-primary"
			case "registered":
				return "text-bg-success"
			case "completed":
				return "text-bg-secondary"
			case "removed":
				return "text-bg-dark"
			default:
				return "text-bg-light"
			}
		},
		"taxonomySourceLabel": func(value string) string {
			switch value {
			case "seed":
				return "内置"
			case "admin":
				return "后台"
			case "system":
				return "系统"
			default:
				return value
			}
		},
		"taskStatusLabel": func(value string) string {
			switch value {
			case "ok":
				return "成功"
			case "partial":
				return "部分失败"
			case "failed":
				return "失败"
			case "running":
				return "运行中"
			default:
				return value
			}
		},
		"fansText": func(min, max int) string {
			switch {
			case min > 0 && max > 0:
				return fmt.Sprintf("%d-%d", min, max)
			case min > 0:
				return fmt.Sprintf("%d+", min)
			case max > 0:
				return fmt.Sprintf("≤%d", max)
			default:
				return "不限"
			}
		},
	}
}

func Build() (*template.Template, error) {
	t := template.New("root").Funcs(funcMap())
	var err error
	t, err = t.ParseFS(FS, "templates/*/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse admin templates: %w", err)
	}
	return t, nil
}

func StaticFS() (http.FileSystem, error) {
	sub, err := fs.Sub(FS, "static")
	if err != nil {
		return nil, err
	}
	return http.FS(sub), nil
}

func Render(c *gin.Context, tpl *template.Template, name string, page Page) {
	page.Path = c.Request.URL.Path
	if page.Flash == "" {
		page.Flash = takeFlash(c)
	}
	c.HTML(http.StatusOK, name, page)
}

const flashCookie = "assistant_admin_flash"

func SetFlash(c *gin.Context, msg string) {
	c.SetCookie(flashCookie, url.QueryEscape(msg), 30, "/admin", "", isHTTPS(c), true)
}

func takeFlash(c *gin.Context) string {
	value, err := c.Cookie(flashCookie)
	if err != nil || value == "" {
		return ""
	}
	c.SetCookie(flashCookie, "", -1, "/admin", "", isHTTPS(c), true)
	decoded, err := url.QueryUnescape(value)
	if err != nil {
		return value
	}
	return decoded
}

func IsHTTPS(c *gin.Context) bool {
	return isHTTPS(c)
}

func isHTTPS(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	return strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
}

type Pager struct {
	Page  int
	Size  int
	Total int64
	Query template.URL
}

func ParsePager(c *gin.Context, defaultSize int) (skip int64, limit int64, pager Pager) {
	page := 1
	if value := c.Query("page"); value != "" {
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			page = n
		}
	}
	if defaultSize <= 0 {
		defaultSize = 20
	}
	pager = Pager{Page: page, Size: defaultSize}
	return int64((page - 1) * defaultSize), int64(defaultSize), pager
}

func (p Pager) Pages() int {
	if p.Size <= 0 {
		return 1
	}
	n := int(p.Total) / p.Size
	if int(p.Total)%p.Size != 0 {
		n++
	}
	if n < 1 {
		n = 1
	}
	return n
}

func (p Pager) HasPrev() bool { return p.Page > 1 }
func (p Pager) HasNext() bool { return p.Page < p.Pages() }
func (p Pager) Prev() int     { return p.Page - 1 }
func (p Pager) Next() int     { return p.Page + 1 }
