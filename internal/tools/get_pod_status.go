package tools

import (
	"context"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

type GetPodStatus struct {
	Src source.Reader
	Fix fixtures.Root // optional; used when Src is nil
}

func (t GetPodStatus) Name() string { return "get_pod_status" }
func (t GetPodStatus) Description() string {
	return "Pod status summary (fixture case= or live namespace=/pod=); read-only"
}

func (t GetPodStatus) Run(ctx context.Context, args map[string]string) (string, error) {
	return resolveSrc(t.Src, t.Fix).PodStatus(ctx, source.QueryFromArgs(args))
}
