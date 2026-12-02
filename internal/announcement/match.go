package announcement

import (
	"regexp"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// matchWildcardValues 是通告门槛里的“不限”取值；nil 同时覆盖字段缺失。
var matchWildcardValues = []interface{}{"", nil, "不限", "泛人群", "大众", "全年龄", "全人群"}

// matchAccountFilter 生成一条通告能否被该账号报名的条件。
// 粉丝区间：通告未设置（0 或缺失）视为不限。
// 受众/城市等级：账号未填写视为待确认，不额外限制通告；通告未填写/不限时也不限制。
func matchAccountFilter(acc MatchAccount) bson.M {
	and := []bson.M{
		{"$or": []bson.M{
			{"fans_min": bson.M{"$lte": acc.Fans}},
			{"fans_min": bson.M{"$in": []interface{}{0, nil}}},
		}},
		{"$or": []bson.M{
			{"fans_max": bson.M{"$gte": acc.Fans}},
			{"fans_max": bson.M{"$in": []interface{}{0, nil}}},
		}},
	}
	if value := strings.TrimSpace(acc.Audience); value != "" {
		and = append(and, matchFieldCondition("audience", value))
	}
	if value := strings.TrimSpace(acc.CityTier); value != "" {
		and = append(and, matchFieldCondition("city_tier", value))
	}
	return bson.M{"$and": and}
}

// matchFieldCondition 判断通告字段为空/不限，或包含账号已填写的取值。
func matchFieldCondition(field, value string) bson.M {
	return bson.M{"$or": []bson.M{
		{field: bson.M{"$in": matchWildcardValues}},
		{field: bson.M{"$regex": matchValuePattern(value), "$options": "i"}},
	}}
}

// matchValuePattern 匹配分隔符之间的完整取值，避免「女性」误命中「女性向」。
func matchValuePattern(value string) string {
	return `(^|[/／、,，|｜;；+＋&＆·\s])` + regexp.QuoteMeta(value) + `($|[/／、,，|｜;；+＋&＆·\s])`
}
