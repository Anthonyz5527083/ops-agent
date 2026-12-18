package tools

import (
	"context"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

type GetMetrics struct {
	Src source.Reader
	Fix fixtures.Root
}

func (t GetMetrics) Name() string { return "get_metrics" }
func (t GetMetrics) Description() string {
	return "CPU/memory snippet (fixture case= or live kubectl top); read-only"
}

func (t GetMetrics) Run(ctx context.Context, args map[string]string) (string, error) {
	return resolveSrc(t.Src, t.Fix).Metrics(ctx, source.QueryFromArgs(args))
}
