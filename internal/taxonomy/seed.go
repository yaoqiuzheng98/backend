package taxonomy

import "sort"

// SeedEntries 是首次启动写入的内置字典。后台修改不会在下次启动被覆盖。
func SeedEntries() []Entry {
	entries := make([]Entry, 0, 256)
	entries = append(entries, cityTierSeeds()...)
	entries = append(entries, regionSeeds()...)
	entries = append(entries, categorySeeds()...)
	entries = append(entries, audienceSeeds()...)
	entries = append(entries, contentFormatSeeds()...)
	for i := range entries {
		entries[i].Enabled = true
		entries[i].Source = SourceSeed
		entries[i].Sort = i
	}
	return entries
}

// DefaultNames 返回内置字典的展示名，供 /api/meta 在字典未加载时兜底。
func DefaultNames(kind string) []string {
	items := SeedEntries()
	names := make([]string, 0)
	seen := make(map[string]bool)
	for _, item := range items {
		if item.Kind != kind || seen[item.Name] {
			continue
		}
		seen[item.Name] = true
		names = append(names, item.Name)
	}
	sort.Strings(names)
	return names
}

func addAliases(entries []Entry, aliases map[string][]string) {
	for i := range entries {
		if values, ok := aliases[entries[i].Code]; ok {
			entries[i].Aliases = append(entries[i].Aliases, values...)
		}
	}
}

func cityTierSeeds() []Entry {
	return []Entry{
		{Kind: KindCityTier, Code: "tier1", Name: TierFirst, Aliases: []string{"一线", "1线"}},
		{Kind: KindCityTier, Code: "tier_new1", Name: TierNewFirst, Aliases: []string{"新一线", "新1线"}},
		{Kind: KindCityTier, Code: "tier2", Name: TierSecond, Aliases: []string{"二线", "2线"}},
		{Kind: KindCityTier, Code: "tier3", Name: TierThird, Aliases: []string{"三线", "四线", "五线", "下沉市场"}},
		{Kind: KindCityTier, Code: "tier_unlimited", Name: TierUnlimited, Aliases: []string{"无限制", "都可以"}},
	}
}

func region(code, name, tier string, aliases ...string) Entry {
	return Entry{Kind: KindRegion, Code: code, Name: name, CityTier: tier, Aliases: aliases}
}

func regionSeeds() []Entry {
	return []Entry{
		region("china", "全国", TierUnlimited, "中国", "全国各地", "全国范围", "不限地域", "不限城市", "不限地区", "线上"),
		region("beijing", "北京", TierFirst, "北京市", "京", "帝都"),
		region("shanghai", "上海", TierFirst, "上海市", "沪", "魔都"),
		region("guangzhou", "广州", TierFirst, "广州市", "穗", "羊城"),
		region("shenzhen", "深圳", TierFirst, "深圳市", "鹏城"),

		region("chengdu", "成都", TierNewFirst, "成都市", "蓉", "蓉城"),
		region("hangzhou", "杭州", TierNewFirst, "杭州市", "杭", "杭城"),
		region("chongqing", "重庆", TierNewFirst, "重庆市", "渝", "山城"),
		region("xian", "西安", TierNewFirst, "西安市", "古城", "长安"),
		region("suzhou", "苏州", TierNewFirst, "苏州市", "姑苏"),
		region("wuhan", "武汉", TierNewFirst, "武汉市", "江城"),
		region("nanjing", "南京", TierNewFirst, "南京市", "金陵"),
		region("tianjin", "天津", TierNewFirst, "天津市", "津", "津门"),
		region("zhengzhou", "郑州", TierNewFirst, "郑州市", "郑", "商都"),
		region("changsha", "长沙", TierNewFirst, "长沙市", "星城"),
		region("dongguan", "东莞", TierNewFirst, "东莞市"),
		region("foshan", "佛山", TierNewFirst, "佛山市"),
		region("ningbo", "宁波", TierNewFirst, "宁波市", "甬", "甬城"),
		region("qingdao", "青岛", TierNewFirst, "青岛市", "岛城", "琴岛"),
		region("shenyang", "沈阳", TierNewFirst, "沈阳市"),
		region("hefei", "合肥", TierNewFirst, "合肥市"),
		region("kunming", "昆明", TierNewFirst, "昆明市", "春城"),

		region("xiamen", "厦门", TierSecond, "厦门市", "鹭岛"),
		region("fuzhou", "福州", TierSecond, "福州市", "榕城"),
		region("wuxi", "无锡", TierSecond, "无锡市"),
		region("changzhou", "常州", TierSecond, "常州市"),
		region("nantong", "南通", TierSecond, "南通市"),
		region("wenzhou", "温州", TierSecond, "温州市"),
		region("jiaxing", "嘉兴", TierSecond, "嘉兴市"),
		region("shaoxing", "绍兴", TierSecond, "绍兴市"),
		region("jinhua", "金华", TierSecond, "金华市"),
		region("taizhou_zj", "台州", TierSecond, "台州市"),
		region("zhuhai", "珠海", TierSecond, "珠海市"),
		region("zhongshan", "中山", TierSecond, "中山市"),
		region("huizhou", "惠州", TierSecond, "惠州市"),
		region("shantou", "汕头", TierSecond, "汕头市"),
		region("quanzhou", "泉州", TierSecond, "泉州市"),
		region("yantai", "烟台", TierSecond, "烟台市"),
		region("weifang", "潍坊", TierSecond, "潍坊市"),
		region("xuzhou", "徐州", TierSecond, "徐州市"),
		region("yangzhou", "扬州", TierSecond, "扬州市"),
		region("yancheng", "盐城", TierSecond, "盐城市"),
		region("taizhou_js", "泰州", TierSecond, "泰州市"),
		region("luoyang", "洛阳", TierSecond, "洛阳市"),
		region("xiangyang", "襄阳", TierSecond, "襄阳市"),
		region("yichang", "宜昌", TierSecond, "宜昌市"),
		region("zhuzhou", "株洲", TierSecond, "株洲市"),
		region("yueyang", "岳阳", TierSecond, "岳阳市"),
		region("ganzhou", "赣州", TierSecond, "赣州市"),
		region("jiujiang", "九江", TierSecond, "九江市"),
		region("wuhu", "芜湖", TierSecond, "芜湖市"),
		region("tangshan", "唐山", TierSecond, "唐山市"),
		region("baoding", "保定", TierSecond, "保定市"),
		region("langfang", "廊坊", TierSecond, "廊坊市"),
		region("qinhuangdao", "秦皇岛", TierSecond, "秦皇岛市"),
		region("handan", "邯郸", TierSecond, "邯郸市"),
		region("baotou", "包头", TierSecond, "包头市"),
		region("ordos", "鄂尔多斯", TierSecond, "鄂尔多斯市"),
		region("daqing", "大庆", TierSecond, "大庆市"),
		region("anshan", "鞍山", TierSecond, "鞍山市"),
		region("fushun", "抚顺", TierSecond, "抚顺市"),
		region("zibo", "淄博", TierSecond, "淄博市"),
		region("weihai", "威海", TierSecond, "威海市"),
		region("linyi", "临沂", TierSecond, "临沂市"),
		region("jining", "济宁", TierSecond, "济宁市"),
		region("xinxiang", "新乡", TierSecond, "新乡市"),
		region("nanyang", "南阳", TierSecond, "南阳市"),
		region("xuchang", "许昌", TierSecond, "许昌市"),
		region("mianyang", "绵阳", TierSecond, "绵阳市"),
		region("deyang", "德阳", TierSecond, "德阳市"),
		region("yibin", "宜宾", TierSecond, "宜宾市"),
		region("zunyi", "遵义", TierSecond, "遵义市"),
		region("liuzhou", "柳州", TierSecond, "柳州市"),
		region("guilin", "桂林", TierSecond, "桂林市"),
		region("dali", "大理", TierSecond, "大理市", "大理州", "大理古城"),
		region("lijiang", "丽江", TierSecond, "丽江市"),
		region("xishuangbanna", "西双版纳", TierSecond, "西双版纳州", "版纳"),
		region("sanya", "三亚", TierSecond, "三亚市"),
		region("haikou", "海口", TierSecond, "海口市"),
		region("shijiazhuang", "石家庄", TierSecond, "石家庄市"),
		region("taiyuan", "太原", TierSecond, "太原市"),
		region("jinan", "济南", TierSecond, "济南市", "泉城"),
		region("nanchang", "南昌", TierSecond, "南昌市"),
		region("guiyang", "贵阳", TierSecond, "贵阳市"),
		region("nanning", "南宁", TierSecond, "南宁市", "邕城"),
		region("changchun", "长春", TierSecond, "长春市"),
		region("harbin", "哈尔滨", TierSecond, "哈尔滨市", "冰城"),
		region("dalian", "大连", TierSecond, "大连市"),
		region("lanzhou", "兰州", TierSecond, "兰州市"),

		region("urumqi", "乌鲁木齐", TierThird, "乌鲁木齐市"),
		region("xining", "西宁", TierThird, "西宁市"),
		region("haibei", "海北", TierThird, "海北州", "海北藏族自治州"),
		region("yinchuan", "银川", TierThird, "银川市"),
		region("hohhot", "呼和浩特", TierThird, "呼和浩特市"),
		// 供应商常见但原字典缺失的城市；统一按三线及以下，海外城市不设等级。
		region("jiangmen", "江门", TierThird),
		region("huzhou", "湖州", TierThird),
		region("zhangzhou", "漳州", TierThird),
		region("zhenjiang", "镇江", TierThird),
		region("suqian", "宿迁", TierThird),
		region("zhaoqing", "肇庆", TierThird),
		region("bengbu", "蚌埠", TierThird),
		region("shangrao", "上饶", TierThird),
		region("huaian", "淮安", TierThird),
		region("jingdezhen", "景德镇", TierThird),
		region("qingyuan", "清远", TierThird),
		region("fuyang", "阜阳", TierThird),
		region("beihai", "北海", TierThird),
		region("shangqiu", "商丘", TierThird),
		region("dezhou", "德州", TierThird),
		region("zhanjiang", "湛江", TierThird),
		region("kaifeng", "开封", TierThird),
		region("meizhou", "梅州", TierThird),
		region("leshan", "乐山", TierThird),
		region("yunfu", "云浮", TierThird),
		region("shanwei", "汕尾", TierThird),
		region("wanning", "万宁", TierThird),
		region("nanchong", "南充", TierThird),
		region("liaocheng", "聊城", TierThird),
		region("anqing", "安庆", TierThird),
		region("yuxi", "玉溪", TierThird),
		region("lishui", "丽水", TierThird),
		region("heze", "菏泽", TierThird),
		region("heyuan", "河源", TierThird),
		region("lianyungang", "连云港", TierThird),
		region("longyan", "龙岩", TierThird),
		region("zhoushan", "舟山", TierThird),
		region("xinyang", "信阳", TierThird),
		region("ezhou", "鄂州", TierThird),
		region("zigong", "自贡", TierThird),
		region("jieyang", "揭阳", TierThird),
		region("chaozhou", "潮州", TierThird),
		region("putian", "莆田", TierThird),
		region("ningde", "宁德", TierThird),
		region("xiaogan", "孝感", TierThird),
		region("puer", "普洱", TierThird),
		region("quzhou", "衢州", TierThird),
		region("anyang", "安阳", TierThird),
		region("xianyang", "咸阳", TierThird),
		region("huangshan", "黄山", TierThird),
		region("tongren", "铜仁", TierThird),
		region("yiyang", "益阳", TierThird),
		region("shiyan", "十堰", TierThird),
		region("chuzhou", "滁州", TierThird),
		region("yanan", "延安", TierThird),
		region("baishan", "白山", TierThird),
		region("ziyang", "资阳", TierThird),
		region("datong", "大同", TierThird),
		region("jingzhou", "荆州", TierThird),
		region("yaan", "雅安", TierThird),
		region("maoming", "茂名", TierThird),
		region("rizhao", "日照", TierThird),
		region("luzhou", "泸州", TierThird),
		region("shaoguan", "韶关", TierThird),
		region("chengde", "承德", TierThird),
		region("xingtai", "邢台", TierThird),
		region("huangshi", "黄石", TierThird),
		region("zhangjiakou", "张家口", TierThird),
		region("cangzhou", "沧州", TierThird),
		region("zaozhuang", "枣庄", TierThird),
		region("kunshan", "昆山", TierThird),
		region("ruian", "瑞安", TierThird),
		region("shuyang", "沭阳", TierThird),
		region("xinmi", "新密", TierThird),
		region("yongcheng", "永城", TierThird),
		region("leling", "乐陵", TierThird),
		region("tongxiang", "桐乡", TierThird),
		region("taicang", "太仓", TierThird),
		region("fuqing", "福清", TierThird),
		region("yiwu", "义乌", TierThird),
		region("changshu", "常熟", TierThird),
		region("zhangjiagang", "张家港", TierThird),
		region("cixi", "慈溪", TierThird),
		region("tengzhou", "滕州", TierThird),
		region("seoul", "首尔", "", "首尔特别市"),
		region("busan", "釜山", "", "釜山市"),
		region("jeju", "济州", "", "济州市", "济州特别自治道"),
		region("bangkok", "曼谷", "", "曼谷市"),
		region("daegu", "大邱", "", "大邱市"),

		region("lhasa", "拉萨", TierThird, "拉萨市"),

		region("hongkong", "香港", TierFirst, "香港特别行政区", "港", "香港岛"),
		region("macau", "澳门", TierFirst, "澳门特别行政区"),
		region("taipei", "台北", TierSecond, "台北市"),
		region("kaohsiung", "高雄", TierSecond, "高雄市"),
		region("taichung", "台中", TierSecond, "台中市"),

		region("hebei", "河北", "", "河北省"),
		region("shanxi", "山西", "", "山西省"),
		region("liaoning", "辽宁", "", "辽宁省"),
		region("jilin", "吉林", "", "吉林省"),
		region("heilongjiang", "黑龙江", "", "黑龙江省"),
		region("jiangsu", "江苏", "", "江苏省"),
		region("zhejiang", "浙江", "", "浙江省"),
		region("anhui", "安徽", "", "安徽省"),
		region("fujian", "福建", "", "福建省"),
		region("jiangxi", "江西", "", "江西省"),
		region("shandong", "山东", "", "山东省"),
		region("henan", "河南", "", "河南省"),
		region("hubei", "湖北", "", "湖北省"),
		region("hunan", "湖南", "", "湖南省"),
		region("guangdong", "广东", "", "广东省"),
		region("hainan", "海南", "", "海南省"),
		region("sichuan", "四川", "", "四川省"),
		region("guizhou", "贵州", "", "贵州省"),
		region("yunnan", "云南", "", "云南省"),
		region("shaanxi", "陕西", "", "陕西省"),
		region("gansu", "甘肃", "", "甘肃省"),
		region("qinghai", "青海", "", "青海省"),
		region("taiwan", "台湾", "", "台湾省"),
		region("neimenggu", "内蒙古", "", "内蒙古自治区"),
		region("guangxi", "广西", "", "广西壮族自治区"),
		region("xizang", "西藏", "", "西藏自治区"),
		region("ningxia", "宁夏", "", "宁夏回族自治区"),
		region("xinjiang", "新疆", "", "新疆维吾尔自治区"),

		region("east_china", "华东", "", "华东地区"),
		region("south_china", "华南", "", "华南地区"),
		region("north_china", "华北", "", "华北地区"),
		region("central_china", "华中", "", "华中地区"),
		region("southwest_china", "西南", "", "西南地区"),
		region("northwest_china", "西北", "", "西北地区"),
		region("northeast_china", "东北", "", "东北地区"),
		region("overseas", "海外", TierUnlimited, "境外", "国外"),
	}
}

func category(code, name string, aliases ...string) Entry {
	return Entry{Kind: KindCategory, Code: code, Name: name, Aliases: aliases}
}

func categorySeeds() []Entry {
	entries := []Entry{
		category("food", "美食", "餐饮", "食品", "烹饪", "做饭", "烘焙", "咖啡", "零食", "餐厅", "美食博主", "美食探店", "吃货", "美食测评"),
		category("visit_shop", "探店", "门店探店", "探店打卡", "探店博主", "探店达人", "线下探店", "打卡", "visit_shop", "到店体验"),
		category("beauty_value", "颜值", "颜值博主", "颜值达人", "颜值类", "高颜值", "美女", "帅哥"),
		category("makeup", "美妆", "彩妆", "化妆", "美妆博主", "化妆品", "美妆护肤"),
		category("skincare", "护肤", "护肤博主", "皮肤管理", "护肤品", "敏感肌"),
		category("outfit", "穿搭", "穿搭博主", "服装", "时尚穿搭", "搭配", "服饰"),
		category("fashion", "时尚", "时尚博主", "潮流", "潮流博主", "时尚类", "时装"),
		category("home", "家居", "家居博主", "家装", "装修", "家居好物", "家电"),
		category("tech", "数码", "数码博主", "3C", "科技", "科技数码", "手机", "电脑", "数码产品"),
		category("maternal", "母婴", "母婴博主", "母婴好物", "孕妈", "宝妈", "婴幼儿", "奶粉", "纸尿裤"),
		category("parenting", "育儿", "育儿博主", "育儿知识", "家庭教育", "育儿经"),
		category("family", "亲子", "亲子博主", "亲子家庭", "亲子游", "亲子活动", "亲子向"),
		category("travel", "旅行", "旅行博主", "旅游", "旅游博主", "出行", "酒店", "民宿", "攻略"),
		category("fitness", "健身", "健身博主", "减肥", "塑形", "运动健身", "瑜伽", "普拉提"),
		category("sports", "运动", "体育", "体育博主", "运动博主", "体育垂类", "运动垂类", "体育类"),
		category("football", "足球", "足球博主", "足球垂类", "足球达人", "足球类"),
		category("basketball", "篮球", "篮球博主", "篮球垂类", "篮球达人"),
		category("family_sports", "亲子运动", "亲子体育", "儿童运动", "亲子运动类"),
		category("outdoor", "户外", "户外博主", "露营", "徒步", "登山", "骑行", "钓鱼"),
		category("auto", "汽车", "汽车博主", "车评", "汽车垂类", "汽车类"),
		category("pet", "宠物", "宠物博主", "萌宠", "猫", "狗", "宠物类"),
		category("game", "游戏", "游戏博主", "电竞", "手游", "游戏类"),
		category("movie", "影视", "影视博主", "电影", "电视剧", "影评", "影视类"),
		category("music", "音乐", "音乐博主", "唱歌", "乐器", "音乐类"),
		category("dance", "舞蹈", "舞蹈博主", "跳舞", "舞蹈类"),
		category("photography", "摄影", "摄影博主", "拍照", "相机", "摄影类"),
		category("emotion", "情感", "情感博主", "恋爱", "婚姻", "情感类"),
		category("workplace", "职场", "职场博主", "求职", "上班族", "职场类"),
		category("finance", "财经", "财经博主", "理财", "投资", "财经类"),
		category("education", "教育", "教育博主", "学习", "考研", "留学", "知识", "教育类"),
		category("campus", "校园", "学生党", "大学生", "校园博主", "校园类"),
		category("life", "生活", "生活博主", "日常", "生活方式", "生活类"),
		category("entertainment", "娱乐", "娱乐博主", "明星", "八卦", "娱乐类"),
		category("anime", "动漫", "动漫博主", "二次元", "漫画", "动漫类"),
		category("art", "艺术", "艺术博主", "绘画", "书法", "艺术类"),
		category("design", "设计", "设计博主", "平面设计", "室内设计", "设计类"),
		category("wedding", "婚礼", "婚礼博主", "婚庆", "婚礼类"),
		category("health", "健康", "健康博主", "养生", "医疗", "健康类"),
		category("agriculture", "三农", "农村", "农业", "乡村", "三农类"),
		category("handmade", "手工", "手作", "DIY", "手工类"),
		category("trendy_toy", "潮玩", "手办", "盲盒", "潮玩类"),
		category("other", "其他", "其它", "未知", "无", "其他类"),
	}
	addAliases(entries, map[string][]string{
		"food":          {"food", "cooking", "酒吧", "酒馆"},
		"visit_shop":    {"visit_shop", "store", "shop", "visit"},
		"beauty_value":  {"beauty value"},
		"makeup":        {"beauty", "makeup"},
		"skincare":      {"skincare", "洗护"},
		"outfit":        {"outfit"},
		"fashion":       {"fashion"},
		"home":          {"home", "decor"},
		"tech":          {"tech", "technology", "开箱"},
		"maternal":      {"motherhood", "baby", "maternal"},
		"parenting":     {"parenting"},
		"family":        {"family"},
		"travel":        {"travel", "tourism", "文旅"},
		"fitness":       {"fitness", "workout"},
		"sports":        {"sports"},
		"football":      {"football", "soccer"},
		"basketball":    {"basketball"},
		"family_sports": {"family sports"},
		"outdoor":       {"outdoor", "camping"},
		"auto":          {"auto", "car"},
		"pet":           {"pet"},
		"game":          {"game", "gaming"},
		"movie":         {"movie", "film"},
		"music":         {"music"},
		"dance":         {"dance"},
		"photography":   {"photography"},
		"emotion":       {"emotion", "relationship", "情侣"},
		"workplace":     {"workplace", "office"},
		"finance":       {"finance"},
		"education":     {"education", "study"},
		"campus":        {"campus", "student", "学生"},
		"life":          {"life", "lifestyle", "好物", "好物种草", "种草", "精致"},
		"entertainment": {"entertainment", "探展咨询"},
		"anime":         {"anime", "acg"},
		"art":           {"art", "文艺"},
		"design":        {"design"},
		"wedding":       {"wedding"},
		"health":        {"health"},
		"agriculture":   {"agriculture", "rural"},
		"handmade":      {"handmade", "diy"},
		"trendy_toy":    {"trendy", "toy", "变形金刚"},
		"other":         {"other"},
	})
	return entries
}

func audience(code, name string, aliases ...string) Entry {
	return Entry{Kind: KindAudience, Code: code, Name: name, Aliases: aliases}
}

func audienceSeeds() []Entry {
	entries := []Entry{
		audience("female", "女性向", "女性", "女生", "女粉", "女性用户", "女性群体", "女性受众", "女生向", "女", "年轻女性"),
		audience("male", "男性向", "男性", "男生", "男粉", "男性用户", "男性群体", "男性受众", "男生向", "男", "年轻男性"),
		audience("family", "亲子", "亲子家庭", "家庭", "家长", "亲子向", "亲子人群", "宝妈宝爸", "亲子用户"),
		audience("maternal", "母婴", "孕妈", "宝妈", "宝爸", "婴幼儿", "新手妈妈", "母婴人群"),
		audience("student", "学生", "学生党", "大学生", "校园", "学生群体", "学生用户"),
		audience("workplace", "职场", "白领", "上班族", "职场人", "职场群体", "职场用户"),
		audience("senior", "中老年", "银发", "老年人", "中老年群体"),
		audience("general", "泛人群", "大众", "全年龄", "全人群", "不限", "无限制", "通用", "都可以"),
	}
	addAliases(entries, map[string][]string{
		"female":    {"female", "women", "woman", "girl"},
		"male":      {"male", "men", "man", "boy"},
		"family":    {"family", "parent", "parents"},
		"maternal":  {"mother", "mom", "baby", "pregnancy"},
		"student":   {"student", "college"},
		"workplace": {"office", "worker"},
		"senior":    {"senior", "elderly"},
		"general":   {"general", "all"},
	})
	return entries
}

func contentFormat(code, name string, aliases ...string) Entry {
	return Entry{Kind: KindContentFormat, Code: code, Name: name, Aliases: aliases}
}

func contentFormatSeeds() []Entry {
	entries := []Entry{
		contentFormat("image_text", "图文", "图片", "图文笔记", "图文种草", "图文内容", "笔记", "图片笔记", "图文向"),
		contentFormat("video", "视频", "短视频", "视频笔记", "视频种草", "vlog", "视频内容", "视频向"),
		contentFormat("live", "直播", "直播带货", "直播内容", "直播向"),
		contentFormat("image_text_video", "图文/视频", "图文视频", "图片视频", "图文+视频", "视频+图文", "均可", "图文和视频"),
		contentFormat("offline", "线下", "线下活动", "线下探店", "到店体验", "线下体验"),
		contentFormat("unlimited", "不限", "无要求"),
	}
	addAliases(entries, map[string][]string{
		"image_text":       {"image", "photo", "picture", "graphic"},
		"video":            {"video", "short"},
		"live":             {"live", "livestream"},
		"image_text_video": {"image+video", "photo+video"},
		"offline":          {"offline"},
		"unlimited":        {"unlimited"},
	})
	return entries
}
