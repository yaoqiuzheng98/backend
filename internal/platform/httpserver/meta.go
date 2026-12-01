package httpserver

import "github.com/gin-gonic/gin"

var metaData = gin.H{
	"categories": []string{
		"美妆", "穿搭", "家居", "数码", "母婴", "美食", "旅行", "健身", "其他",
	},
	"audiences": []string{
		"女性向", "男性向", "不限",
	},
	"city_tiers": []string{
		"一线城市", "新一线城市", "二线城市", "三线及以下", "不限",
	},
	"account_statuses": []string{
		"active", "paused", "archived",
	},
	"schedule_statuses": []string{
		"planned", "done", "canceled",
	},
}

func (s *Server) meta(c *gin.Context) {
	ok(c, metaData)
}
