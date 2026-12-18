package tools

import (
	"context"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

type GetEvents struct {
	Src source.Reader
	Fix fixtures.Root
}

func (t GetEvents) Name() string { return "get_events" }
func (t GetEvents) Description() string {
	return "Warning/Normal events (fixture case= or live namespace=/pod=); read-only"
}

func (t GetEvents) Run(ctx context.Context, args map[string]string) (string, error) {
	return resolveSrc(t.Src, t.Fix).Events(ctx, source.QueryFromArgs(args))
}
