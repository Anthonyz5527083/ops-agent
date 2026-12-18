package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

// Server exposes the existing run / eval loop over HTTP for the web UI.
// It uses the same fixtures, tools, planner choice and session store as the CLI.
type Server struct {
	Fix       fixtures.Root
	DataDir   string
	EvalDir   string
	CasesPath string
	Planner   agent.Planner
	// PlannerName is "stub" or "openai", reported to the UI.
	PlannerName string
	// WebDir is the built frontend (web/dist). Empty disables static serving.
	WebDir string
	// SourceMode is "fixture" or "kubectl".
	SourceMode string
	// LearnedDir is where -record style saves go for API runs with record=true.
	LearnedDir string
}

type toolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type caseInfo struct {
	ID           string            `json:"id"`
	DefaultInput string            `json:"default_input"`
	Files        map[string]string `json:"files"`
}

var caseOrder = []string{"crashloop", "imagepull", "oom", "pending", "authfail"}

var fixtureFiles = []string{"pod_status.txt", "events.txt", "app.log", "metrics.txt"}

func (s *Server) registry() *tools.Registry {
	return tools.RegistryFromFixtures(s.Fix)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/meta", s.handleMeta)
	mux.HandleFunc("POST /api/run", s.handleRun)
	mux.HandleFunc("GET /api/sessions", s.handleSessions)
	mux.HandleFunc("GET /api/sessions/{id}", s.handleSession)
	mux.HandleFunc("GET /api/eval", s.handleEval)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "no such endpoint")
	})
	mux.HandleFunc("/", s.handleStatic)
	return mux
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	var list []toolInfo
	for _, t := range []tools.Tool{
		tools.GetPodStatus{Fix: s.Fix},
		tools.GetEvents{Fix: s.Fix},
		tools.ReadLog{Fix: s.Fix},
		tools.GrepError{Fix: s.Fix},
		tools.GetMetrics{Fix: s.Fix},
	} {
		list = append(list, toolInfo{Name: t.Name(), Description: t.Description()})
	}
	ids, err := s.Fix.ListCases()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	sort.Slice(ids, func(i, j int) bool {
		return caseRank(ids[i]) < caseRank(ids[j]) || (caseRank(ids[i]) == caseRank(ids[j]) && ids[i] < ids[j])
	})
	cases := []caseInfo{}
	for _, id := range ids {
		c := caseInfo{ID: id, DefaultInput: DefaultInput(id), Files: map[string]string{}}
		for _, name := range fixtureFiles {
			if txt, err := s.Fix.ReadFile(id, name); err == nil {
				c.Files[name] = txt
			}
		}
		cases = append(cases, c)
	}

	evalCases, err := eval.LoadCases(s.CasesPath)
	if err != nil {
		evalCases = nil
	}
	type evalCaseBrief struct {
		ID    string `json:"id"`
		Input string `json:"input"`
		Case  string `json:"case"`
	}
	briefs := []evalCaseBrief{}
	for _, c := range evalCases {
		briefs = append(briefs, evalCaseBrief{ID: c.ID, Input: c.Input, Case: c.Case})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"planner":     s.PlannerName,
		"source":      firstNonEmpty(s.SourceMode, "fixture"),
		"max_steps":   8,
		"tools":       list,
		"cases":       cases,
		"eval_cases":  briefs,
		"learned_dir": s.LearnedDir,
	})
}

type runRequest struct {
	Case     string `json:"case"`
	Input    string `json:"input"`
	MaxSteps int    `json:"max_steps"`
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	req.Case = strings.TrimSpace(req.Case)
	req.Input = strings.TrimSpace(req.Input)
	if req.Case != "" {
		if _, err := os.Stat(s.Fix.CaseDir(req.Case)); err != nil || strings.ContainsAny(req.Case, `/\\.`) {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("unknown case %q", req.Case))
			return
		}
	}
	// same input rules as `ops-agent run`
	text := req.Input
	if text == "" && req.Case != "" {
		text = DefaultInput(req.Case)
	}
	if text == "" && req.Case == "" {
		writeErr(w, http.StatusBadRequest, "need case or input")
		return
	}
	maxSteps := req.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 8
	}
	if maxSteps > 32 {
		maxSteps = 32
	}
	freePlan := s.PlannerName == "openai" || s.SourceMode == "kubectl"
	var resolved string
	if freePlan {
		resolved = req.Case
	} else {
		resolved = fixtures.ResolveCase(text, req.Case)
	}
	var available []string
	if s.SourceMode != "kubectl" {
		available, _ = s.Fix.ListCases()
	}
	loop := &agent.Loop{
		Planner:        s.Planner,
		Tools:          s.registry(),
		Store:          agent.NewStore(s.DataDir),
		MaxSteps:       maxSteps,
		LockCase:       !freePlan,
		FreePlan:       freePlan,
		SourceMode:     firstNonEmpty(s.SourceMode, "fixture"),
		AvailableCases: available,
	}
	sess := agent.NewSession("", text, resolved)
	sess.SourceMode = loop.SourceMode
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	res, err := loop.Run(ctx, sess)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, runResponse(resolved, sess, res))
}

func runResponse(resolved string, sess *agent.Session, res *agent.Result) map[string]any {
	return map[string]any{
		"case":    resolved,
		"session": sess,
		"answer":  res.Answer,
		"cause":   res.Cause,
		"trace":   res.Trace,
	}
}

type sessionSummary struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	UserInput  string    `json:"user_input"`
	CaseID     string    `json:"case_id"`
	FinalCause string    `json:"final_cause,omitempty"`
	StepsUsed  int       `json:"steps_used"`
	Retried    bool      `json:"retried"`
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	out := []sessionSummary{}
	entries, err := os.ReadDir(s.DataDir)
	if err != nil && !os.IsNotExist(err) {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	store := agent.NewStore(s.DataDir)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		sess, err := store.Load(strings.TrimSuffix(name, ".json"))
		if err != nil {
			continue
		}
		out = append(out, sessionSummary{
			ID: sess.ID, CreatedAt: sess.CreatedAt, UserInput: sess.UserInput, CaseID: sess.CaseID,
			FinalCause: sess.FinalCause, StepsUsed: sess.StepsUsed, Retried: sess.Retried,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || strings.ContainsAny(id, `/\\`) || strings.Contains(id, "..") {
		writeErr(w, http.StatusBadRequest, "bad session id")
		return
	}
	sess, err := agent.NewStore(s.DataDir).Load(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

type evalRow struct {
	ID           string   `json:"id"`
	OK           bool     `json:"ok"`
	ToolHit      float64  `json:"tool_hit"`
	CauseHit     bool     `json:"cause_hit"`
	Steps        int      `json:"steps"`
	Retried      bool     `json:"retried"`
	MissingTools []string `json:"missing_tools"`
	Cause        string   `json:"cause"`
	Err          string   `json:"err,omitempty"`
}

func (s *Server) handleEval(w http.ResponseWriter, r *http.Request) {
	cases, err := eval.LoadCases(s.CasesPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	rep, err := eval.Run(r.Context(), cases, s.Fix, s.EvalDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	rows := []evalRow{}
	for _, x := range rep.Results {
		miss := x.MissingTools
		if miss == nil {
			miss = []string{}
		}
		rows = append(rows, evalRow{ID: x.ID, OK: x.OK, ToolHit: x.ToolHit, CauseHit: x.CauseHit, Steps: x.Steps,
			Retried: x.Retried, MissingTools: miss, Cause: x.Cause, Err: x.Err})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":          rep.Total,
		"tool_hit_rate":  rep.ToolHitRate,
		"cause_hit_rate": rep.CauseHitRate,
		"avg_steps":      rep.AvgSteps,
		"retry_example":  rep.RetryExample,
		"planner":        "stub",
		"results":        rows,
		"text":           eval.FormatReport(rep),
	})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.WebDir == "" {
		http.NotFound(w, r)
		return
	}
	root := os.DirFS(s.WebDir)
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	if _, err := fs.Stat(root, p); err != nil {
		// SPA fallback
		p = "index.html"
	}
	http.ServeFileFS(w, r, root, p)
}

func caseRank(id string) int {
	for i, c := range caseOrder {
		if c == id {
			return i
		}
	}
	return len(caseOrder)
}

// DefaultInput matches the CLI defaults used by `ops-agent run -case <id>`.
func DefaultInput(caseID string) string {
	switch caseID {
	case "crashloop":
		return "payment-api CrashLoopBackOff, configmap maybe missing"
	case "imagepull":
		return "checkout ImagePullBackOff Failed to pull image"
	case "oom":
		return "batch-worker OOMKilled exit 137"
	case "pending":
		return "ml-train Pending FailedScheduling Insufficient cpu"
	case "authfail":
		return "orders-gateway 401 Unauthorized Forbidden secret"
	default:
		return caseID
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
