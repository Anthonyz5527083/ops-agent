package tools

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

func fixtureRoot(t *testing.T) fixtures.Root {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	return fixtures.Root{Dir: root}
}

func TestReadOnlyRefuseWrite(t *testing.T) {
	fix := fixtureRoot(t)
	reg := NewRegistry(ReadLog{Fix: fix})
	_, err := reg.Call("read_log", map[string]string{
		"case":   "crashloop",
		"delete": "pod/foo",
	})
	if err == nil {
		t.Fatal("expected refuse write-like arg")
	}
}

func TestReadLogCrashloop(t *testing.T) {
	fix := fixtureRoot(t)
	reg := NewRegistry(ReadLog{Fix: fix}, GrepError{Fix: fix})
	out, err := reg.Call("read_log", map[string]string{"case": "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("empty log")
	}
	g, err := reg.Call("grep_error", map[string]string{"case": "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if g == "no known error keywords matched" {
		t.Fatalf("expected keyword hits, got %q", g)
	}
}
