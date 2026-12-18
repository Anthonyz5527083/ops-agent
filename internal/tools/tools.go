package tools

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

// Tool is a single read-only investigation step.
type Tool interface {
	Name() string
	Description() string
	Run(ctx context.Context, args map[string]string) (string, error)
}

// Registry holds named tools.
type Registry struct {
	byName map[string]Tool
}

func NewRegistry(list ...Tool) *Registry {
	r := &Registry{byName: make(map[string]Tool, len(list))}
	for _, t := range list {
		r.byName[t.Name()] = t
	}
	return r
}

// Available is shared by the API metadata and the tool registry.
func Available(mode source.Mode, src source.Reader) []Tool {
	list := []Tool{
		GetPodStatus{Src: src},
		GetEvents{Src: src},
		ReadLog{Src: src},
		GrepError{Src: src},
	}
	if mode != source.ModeClientGo {
		list = append(list, GetMetrics{Src: src})
	}
	return list
}

func RegistryFrom(src source.Reader) *Registry {
	return NewRegistry(Available(src.Mode(), src)...)
}

// RegistryFromFixtures keeps the old fixture-root wiring used by eval/demo.
func RegistryFromFixtures(fix fixtures.Root) *Registry {
	return RegistryFrom(source.NewFixture(fix.Dir))
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.byName[name]
	return t, ok
}

func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.byName))
	for n := range r.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// writeLikeKeys are args that imply a mutating kubectl / shell action.
var writeLikeKeys = []string{
	"apply", "create", "delete", "patch", "replace", "scale",
	"exec", "cp", "edit", "rollout", "drain", "cordon",
	"write", "rm", "mv", "chmod",
}

// RefuseWriteArgs returns an error if args look like a write / mutate action.
func RefuseWriteArgs(tool string, args map[string]string) error {
	for k, v := range args {
		lk := strings.ToLower(k)
		lv := strings.ToLower(v)
		for _, bad := range writeLikeKeys {
			if lk == bad || strings.Contains(lk, bad) {
				return fmt.Errorf("%s: refused write-like arg %q (tools are read-only)", tool, k)
			}
			if strings.Contains(lv, "kubectl "+bad) || strings.HasPrefix(lv, bad+" ") {
				return fmt.Errorf("%s: refused write-like value in %q (tools are read-only)", tool, k)
			}
		}
	}
	return nil
}

// Call looks up a tool, checks read-only, and runs it.
func (r *Registry) Call(ctx context.Context, name string, args map[string]string) (string, error) {
	t, ok := r.byName[name]
	if !ok {
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if err := RefuseWriteArgs(name, args); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return t.Run(ctx, args)
}

func resolveSrc(src source.Reader, fix fixtures.Root) source.Reader {
	if src != nil {
		return src
	}
	return source.NewFixture(fix.Dir)
}
