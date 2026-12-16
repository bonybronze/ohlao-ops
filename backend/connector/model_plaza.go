package connector

import "context"

// ModelPlazaModel 模型广场里的一条记录（按 分组 × 模型 展开）。
type ModelPlazaModel struct {
	GroupID     int64
	GroupName   string
	Platform    string
	Name        string
	Description string
	Vendor      string
	BillingMode string
	BillingExpr string
	Endpoints   []string
	Groups      []string

	InputPrice      float64
	OutputPrice     float64
	CacheReadPrice  float64
	CacheWritePrice float64
	PerRequestPrice float64
	ModelRatio      float64
	CompletionRatio float64
	ModelPrice      float64
	QuotaType       int

	Pricing  map[string]any
	Official map[string]any
	Raw      map[string]any
}

// ModelPlazaResult 一次模型广场抓取的汇总。
type ModelPlazaResult struct {
	Groups   int
	Models   int
	Items    []ModelPlazaModel
	Complete bool
}

// ModelPlazaGetter 由支持模型广场抓取的上游实现。
type ModelPlazaGetter interface {
	GetModelPlaza(ctx context.Context, ch *Channel, session *AuthSession) (*ModelPlazaResult, error)
}
