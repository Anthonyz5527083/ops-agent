package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	root := filepath.Join("..", "..")
	dir := t.TempDir()
	return &Server{
		Fix:         fixtures.Root{Dir: filepath.Join(root, "testdata", "fixtures")},
		DataDir:     dir,
		EvalDir:     filepath.Join(dir, "eval"),
		CasesPath:   filepath.Join(root, "testdata", "eval", "cases.json"),
		Planner:     agent.StubPlanner{},
		PlannerName: "stub",
	}
}

func TestRunCrashloop(t *testing.T) {
	srv := newTestServer(t)
	h := srv.Handler()
	body := bytes.NewBufferString(`{"case":"crashloop"}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Case    string         `json:"case"`
		Session *agent.Session `json:"session"`
		Trace   []string       `json:"trace"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Case != "crashloop" || out.Session.StepsUsed != 6 || !out.Session.Retried {
		t.Fatalf("unexpected result: case=%s steps=%d retried=%v", out.Case, out.Session.StepsUsed, out.Session.Retried)
	}
	if _, err := agent.NewStore(srv.DataDir).Load(out.Session.ID); err != nil {
		t.Fatalf("session not saved: %v", err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sessions", nil))
	var list []sessionSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 {
		t.Fatalf("sessions=%d want 1", len(list))
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	h := newTestServer(t).Handler()
	for _, body := range []string{`{}`, `{"case":"../etc"}`, `{"case":"nope"}`} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/run", bytes.NewBufferString(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status=%d want 400", body, rec.Code)
		}
	}
}

func TestMetaAndEval(t *testing.T) {
	h := newTestServer(t).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	var meta struct {
		Cases []caseInfo `json:"cases"`
		Tools []toolInfo `json:"tools"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if len(meta.Cases) != 5 || meta.Cases[0].ID != "crashloop" || len(meta.Tools) != 5 {
		t.Fatalf("meta cases=%d tools=%d", len(meta.Cases), len(meta.Tools))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/eval", nil))
	var rep struct {
		Total        int     `json:"total"`
		CauseHitRate float64 `json:"cause_hit_rate"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rep)
	if rep.Total != 15 || rep.CauseHitRate != 1 {
		t.Fatalf("eval total=%d cause=%.2f", rep.Total, rep.CauseHitRate)
	}
}
