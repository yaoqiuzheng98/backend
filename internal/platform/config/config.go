package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Server   ServerConfig   `toml:"server"`
	Mongo    MongoConfig    `toml:"mongo"`
	Session  SessionConfig  `toml:"session"`
	Redbook  RedbookConfig  `toml:"redbook"`
	DeepSeek DeepSeekConfig `toml:"deepseek"`
	Wechat   WechatConfig   `toml:"wechat"`
	Crab     CrabConfig     `toml:"crab"`
	Tungea   TungeaConfig   `toml:"tungea"`
	Bowl     BowlConfig     `toml:"bowl"`
	Admin    AdminConfig    `toml:"admin"`
}

type ServerConfig struct {
	Addr     string `toml:"addr"`
	BasePath string `toml:"base_path"`
}

type MongoConfig struct {
	URI                   string `toml:"uri"`
	Database              string `toml:"database"`
	ConnectTimeoutSeconds int    `toml:"connect_timeout_seconds"`
}

type SessionConfig struct {
	TTLHours int `toml:"ttl_hours"`
}

type RedbookConfig struct {
	BaseURL        string `toml:"base_url"`
	AuthUser       string `toml:"auth_user"`
	AuthPass       string `toml:"auth_pass"`
	TimeoutSeconds int    `toml:"timeout_seconds"`
}

type DeepSeekConfig struct {
	APIKey          string `toml:"api_key"`
	BaseURL         string `toml:"base_url"`
	Model           string `toml:"model"`
	Thinking        string `toml:"thinking"`
	ReasoningEffort string `toml:"reasoning_effort"`
	TimeoutSeconds  int    `toml:"timeout_seconds"`
}

type WechatConfig struct {
	AppID         string `toml:"appid"`
	Secret        string `toml:"secret"`
	AllowDevLogin bool   `toml:"allow_dev_login"`
}

// CrabConfig 是「螃蟹通告」采集源配置。
// 后续新增供应商时，各自增加配置段和 collector.Provider 实现即可。
type CrabConfig struct {
	Enabled           bool   `toml:"enabled"`
	BaseURL           string `toml:"base_url"`
	Token             string `toml:"token"`
	TimeoutSeconds    int    `toml:"timeout_seconds"`
	PageSize          int    `toml:"page_size"`
	TaskTypes         []int  `toml:"task_types"`
	Platform          int    `toml:"platform"`
	Tag               string `toml:"tag"`
	RequestIntervalMS int    `toml:"request_interval_ms"`
	Cron              string `toml:"cron"`
	OwnerOpenID       string `toml:"owner_openid"`
}

// TungeaConfig 是「探鲸」采集源配置。
// 列表接口不需要鉴权；详情接口用 Bearer Token，Token 只放配置或环境变量。
type TungeaConfig struct {
	Enabled           bool   `toml:"enabled"`
	BaseURL           string `toml:"base_url"`
	Token             string `toml:"token"`
	ApplyKey          string `toml:"apply_key"`
	TimeoutSeconds    int    `toml:"timeout_seconds"`
	PageSize          int    `toml:"page_size"`
	RequestIntervalMS int    `toml:"request_interval_ms"`
	FetchDetail       bool   `toml:"fetch_detail"`
	DownloadImages    bool   `toml:"download_images"`
	Cron              string `toml:"cron"`
	OwnerOpenID       string `toml:"owner_openid"`
}

// BowlConfig 是「一碗通告」采集源配置。
// 列表和详情都不需要鉴权；city_code 为空表示全国，440100 表示广州。
type BowlConfig struct {
	Enabled           bool   `toml:"enabled"`
	BaseURL           string `toml:"base_url"`
	TimeoutSeconds    int    `toml:"timeout_seconds"`
	PageSize          int    `toml:"page_size"`
	RequestIntervalMS int    `toml:"request_interval_ms"`
	CityCode          string `toml:"city_code"`
	FetchDetail       bool   `toml:"fetch_detail"`
	DownloadImages    bool   `toml:"download_images"`
	Cron              string `toml:"cron"`
	OwnerOpenID       string `toml:"owner_openid"`
}

type AdminConfig struct {
	Username     string `toml:"username"`
	Password     string `toml:"password"`
	PasswordHash string `toml:"password_hash"`
	TTLHours     int    `toml:"ttl_hours"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.BasePath == "" {
		c.Server.BasePath = "/api"
	}
	if c.Mongo.URI == "" {
		c.Mongo.URI = "mongodb://localhost:27017"
	}
	if c.Mongo.Database == "" {
		c.Mongo.Database = "xhs_pool"
	}
	if c.Mongo.ConnectTimeoutSeconds <= 0 {
		c.Mongo.ConnectTimeoutSeconds = 5
	}
	if c.Session.TTLHours <= 0 {
		c.Session.TTLHours = 720
	}
	if c.Redbook.BaseURL == "" {
		c.Redbook.BaseURL = "http://127.0.0.1:18080"
	}
	if c.Redbook.TimeoutSeconds <= 0 {
		c.Redbook.TimeoutSeconds = 15
	}
	if c.DeepSeek.APIKey == "" {
		c.DeepSeek.APIKey = os.Getenv("DEEPSEEK_API_KEY")
	}
	if c.DeepSeek.BaseURL == "" {
		c.DeepSeek.BaseURL = "https://api.deepseek.com"
	}
	if c.DeepSeek.Model == "" {
		c.DeepSeek.Model = "deepseek-flash"
	}
	if c.DeepSeek.Thinking == "" {
		c.DeepSeek.Thinking = "disabled"
	}
	if c.DeepSeek.ReasoningEffort == "" {
		c.DeepSeek.ReasoningEffort = "low"
	}
	if c.DeepSeek.TimeoutSeconds <= 0 {
		c.DeepSeek.TimeoutSeconds = 60
	}
	if c.Crab.Token == "" {
		c.Crab.Token = os.Getenv("CRAB_TOKEN")
	}
	if c.Crab.BaseURL == "" {
		c.Crab.BaseURL = "https://api.crabindex.com/v3"
	}
	if c.Crab.TimeoutSeconds <= 0 {
		c.Crab.TimeoutSeconds = 15
	}
	if c.Crab.PageSize <= 0 {
		c.Crab.PageSize = 20
	}
	if len(c.Crab.TaskTypes) == 0 {
		c.Crab.TaskTypes = []int{1, 2, 3}
	}
	if c.Crab.RequestIntervalMS <= 0 {
		c.Crab.RequestIntervalMS = 500
	}
	if c.Crab.OwnerOpenID == "" {
		c.Crab.OwnerOpenID = "admin"
	}
	if c.Tungea.Token == "" {
		c.Tungea.Token = os.Getenv("TUNGEA_TOKEN")
	}
	if c.Tungea.ApplyKey == "" {
		c.Tungea.ApplyKey = os.Getenv("TUNGEA_APPLY_KEY")
	}
	if c.Tungea.BaseURL == "" {
		c.Tungea.BaseURL = "https://api-portal.tungea.com"
	}
	if c.Tungea.TimeoutSeconds <= 0 {
		c.Tungea.TimeoutSeconds = 15
	}
	if c.Tungea.PageSize <= 0 {
		c.Tungea.PageSize = 50
	}
	if c.Tungea.RequestIntervalMS <= 0 {
		c.Tungea.RequestIntervalMS = 500
	}
	if c.Tungea.OwnerOpenID == "" {
		c.Tungea.OwnerOpenID = "admin"
	}
	if c.Bowl.BaseURL == "" {
		c.Bowl.BaseURL = "https://athena-usr.zaihuiyun.com"
	}
	if c.Bowl.TimeoutSeconds <= 0 {
		c.Bowl.TimeoutSeconds = 15
	}
	if c.Bowl.PageSize <= 0 {
		c.Bowl.PageSize = 50
	}
	if c.Bowl.RequestIntervalMS <= 0 {
		c.Bowl.RequestIntervalMS = 500
	}
	if c.Bowl.OwnerOpenID == "" {
		c.Bowl.OwnerOpenID = "admin"
	}
	if c.Admin.TTLHours <= 0 {
		c.Admin.TTLHours = 24
	}
}

func (c *Config) validate() error {
	if strings.TrimSpace(c.Server.Addr) == "" {
		return fmt.Errorf("server.addr is required")
	}
	if !strings.HasPrefix(c.Server.BasePath, "/") {
		return fmt.Errorf("server.base_path must start with /")
	}
	if strings.TrimSpace(c.Mongo.URI) == "" {
		return fmt.Errorf("mongo.uri is required")
	}
	if strings.TrimSpace(c.Mongo.Database) == "" {
		return fmt.Errorf("mongo.database is required")
	}
	if strings.TrimSpace(c.Redbook.BaseURL) == "" {
		return fmt.Errorf("redbook.base_url is required")
	}
	switch c.DeepSeek.Thinking {
	case "enabled", "disabled":
	default:
		return fmt.Errorf("deepseek.thinking must be enabled or disabled")
	}
	switch c.DeepSeek.ReasoningEffort {
	case "low", "high", "max":
	default:
		return fmt.Errorf("deepseek.reasoning_effort must be low, high or max")
	}
	return nil
}
