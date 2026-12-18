package tools

import (
	"context"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

type ReadLog struct {
	Src source.Reader
	Fix fixtures.Root
}

func (t ReadLog) Name() string { return "read_log" }
func (t ReadLog) Description() string {
	return "Pod/container log snippet (fixture case=/path= or live namespace=/pod=); read-only"
}

func (t ReadLog) Run(ctx context.Context, args map[string]string) (string, error) {
	return resolveSrc(t.Src, t.Fix).Log(ctx, source.QueryFromArgs(args))
}
