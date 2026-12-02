package collector

import "time"

const (
	ProgressRunning = "running"
	ProgressOK      = "ok"
	ProgressPartial = "partial"
	ProgressFailed  = "failed"
)

// Progress 是一次采集任务的实时进度快照。
type Progress struct {
	Provider   string     `json:"provider"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	UpdatedAt  time.Time  `json:"updated_at"`

	Page      int `json:"page"`
	MaxPages  int `json:"max_pages"`
	PageItems int `json:"page_items"`

	Fetched int `json:"fetched"`
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`

	Current   string `json:"current,omitempty"`
	Message   string `json:"message,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms"`
}
