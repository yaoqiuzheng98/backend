package httpserver

import (
	"context"
	"time"

	"xhs-pool/internal/taxonomy"

	"github.com/gin-gonic/gin"
)

var metaData = gin.H{
	"categories":      taxonomy.DefaultNames(taxonomy.KindCategory),
	"audiences":       taxonomy.DefaultNames(taxonomy.KindAudience),
	"city_tiers":      taxonomy.DefaultNames(taxonomy.KindCityTier),
	"content_formats": taxonomy.DefaultNames(taxonomy.KindContentFormat),
	"regions":         taxonomy.DefaultNames(taxonomy.KindRegion),
	"account_statuses": []string{
		"active", "paused", "archived",
	},
	"schedule_statuses": []string{
		"planned", "done", "canceled",
	},
}

func (s *Server) meta(c *gin.Context) {
	data := gin.H{
		"categories":        metaData["categories"],
		"audiences":         metaData["audiences"],
		"city_tiers":        metaData["city_tiers"],
		"content_formats":   metaData["content_formats"],
		"regions":           metaData["regions"],
		"account_statuses":  metaData["account_statuses"],
		"schedule_statuses": metaData["schedule_statuses"],
	}
	if s.taxonomies != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if names, err := s.taxonomies.Names(ctx, taxonomy.KindCategory); err == nil && len(names) > 0 {
			data["categories"] = names
		}
		if names, err := s.taxonomies.Names(ctx, taxonomy.KindAudience); err == nil && len(names) > 0 {
			data["audiences"] = names
		}
		if names, err := s.taxonomies.Names(ctx, taxonomy.KindCityTier); err == nil && len(names) > 0 {
			data["city_tiers"] = names
		}
		if names, err := s.taxonomies.Names(ctx, taxonomy.KindContentFormat); err == nil && len(names) > 0 {
			data["content_formats"] = names
		}
		if names, err := s.taxonomies.Names(ctx, taxonomy.KindRegion); err == nil && len(names) > 0 {
			data["regions"] = names
		}
	}
	ok(c, data)
}
