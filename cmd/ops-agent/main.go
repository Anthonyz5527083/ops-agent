package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/server"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		os.Exit(cmdServe(os.Args[2:]))
	case "run":
		os.Exit(cmdRun(os.Args[2:]))
	case "compare":
		os.Exit(cmdCompare(os.Args[2:]))
	case "eval":
		os.Exit(cmdEval(os.Args[2:]))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `ops-agent — read-only K8s/ops troubleshooting loop

Usage:
  ops-agent run  -case crashloop [-planner auto|rules|evidence|stub|deepseek|openai|legacy]
  ops-agent run  -source client-go|kubectl -namespace default -pod NAME [-record] [-timeout 3m]
  ops-agent serve [-addr 127.0.0.1:8080] [-source fixture|client-go|kubectl|auto] [-planner auto] [-max-inflight 4] [-timeout 3m]
  ops-agent run  -input "payment-api CrashLoopBackOff"
  ops-agent compare -verify docs/experiments/v1/report.json
  ops-agent compare [-live] [-repeat 2] [-budget 6144] [-out data/compare]
  ops-agent eval [-planner stub|rules|deepseek|openai] [-cases file.json]

Env:
  DEEPSEEK_API_KEY / DEEPSEEK_MODEL       -planner deepseek, or OPS_AGENT_LLM=deepseek for run -planner auto
  OPENAI_API_KEY / OPS_AGENT_LLM=openai   optional LLM for run -planner auto (otherwise offline rules)
  OPS_AGENT_MODEL / OPENAI_BASE_URL       optional
`)
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	sourceFlag := fs.String("source", envOr("OPS_AGENT_SOURCE", "fixture"), "fixture, client-go, kubectl or auto")
	namespace := fs.String("namespace", "default", "pod namespace")
	pod := fs.String("pod", "", "fixed pod name for live reads")
	timeout := fs.Duration("timeout", 3*time.Minute, "deadline per investigation")
	mode := fs.String("planner", "auto", "auto, rules, evidence, stub, deepseek, openai or legacy")
	record := fs.Bool("record", false, "also save a replayable fixture")
	learnedDir := fs.String("learned", "data/learned", "recorded fixtures directory")
	caseID := fs.String("case", "", "fixture folder name under -fixtures")
	input := fs.String("input", "", "free-text error / log snippet")
	maxSteps := fs.Int("max-steps", 8, "max plan/tool steps")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	quiet := fs.Bool("quiet", false, "only print final answer")
	_ = fs.Parse(args)

	if *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "-timeout must be positive")
		return 2
	}
	target, planner, label, err := configure(*sourceFlag, *namespace, *pod, *fixDir, *mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	loop := &agent.Loop{Planner: planner, Store: agent.NewStore(*dataDir), MaxSteps: *maxSteps}
	if *record {
		loop.RecordDir = *learnedDir
	}
	sess, err := target.Prepare(loop, *input, *caseID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	interrupt, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(interrupt, *timeout)
	defer cancel()
	res, err := loop.Run(ctx, sess)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(sess.FallbackSteps) > 0 {
		fmt.Fprintf(os.Stderr, "warning: offline planner fallback at steps %v\n", sess.FallbackSteps)
	}
	if !*quiet {
		fmt.Printf("planner=%s source=%s case=%s session=%s steps=%d\n", label, target.Mode, sess.CaseID, sess.ID, sess.StepsUsed)
		for _, t := range res.Trace {
			fmt.Println(t)
		}
		fmt.Println("---")
	}
	fmt.Println(res.Answer)
	if *quiet && res.LearnedPath != "" {
		fmt.Println("recorded learned case ->", res.LearnedPath)
	}
	if *record && res.LearnedPath == "" {
		fmt.Fprintln(os.Stderr, "recording failed")
		return 1
	}
	fmt.Printf("\n(session saved to %s/%s.json)\n", *dataDir, sess.ID)
	return 0
}

func cmdEval(args []string) int {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	mode := fs.String("planner", "stub", "stub, rules (offline), deepseek or openai (requires API key, no fallback)")
	casesPath := fs.String("cases", "", "eval JSON (defaults to cases.json for stub, grounded.json otherwise)")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	dataDir := fs.String("data", "data/eval", "session dir for eval runs")
	_ = fs.Parse(args)

	switch *mode {
	case "stub", "rules", "deepseek", "openai":
	default:
		fmt.Fprintln(os.Stderr, "eval requires an explicit planner: stub, rules, deepseek or openai")
		return 2
	}
	planner, label, err := buildPlanner(*mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if *casesPath == "" {
		*casesPath = "testdata/eval/grounded.json"
		if *mode == "stub" {
			*casesPath = "testdata/eval/cases.json"
		}
	}
	cases, err := eval.LoadCases(*casesPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("planner: %s  cases: %s\n", label, *casesPath)
	rep, err := eval.RunWithPlanner(context.Background(), cases, fixtures.Root{Dir: *fixDir}, *dataDir, planner)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(eval.FormatReport(rep))
	for _, r := range rep.Results {
		if !r.OK {
			return 1
		}
	}
	return 0
}

func buildPlanner(mode string) (agent.Planner, string, error) {
	switch mode {
	case "auto":
		if strings.EqualFold(os.Getenv("OPS_AGENT_LLM"), "deepseek") {
			p := agent.NewDeepSeekPlanner(agent.RulesPlanner{})
			return p, "deepseek/" + p.Model + " (rules fallback)", nil
		}
		if os.Getenv("OPENAI_API_KEY") != "" || strings.EqualFold(os.Getenv("OPS_AGENT_LLM"), "openai") {
			p := agent.NewOpenAIPlanner(agent.RulesPlanner{})
			return p, "openai/" + p.Model + " (rules fallback)", nil
		}
		fallthrough
	case "rules":
		return agent.RulesPlanner{}, "rules (offline)", nil
	case "stub":
		return agent.StubPlanner{}, "stub (scripted)", nil
	case "deepseek":
		p := agent.NewDeepSeekPlanner(nil)
		if p.APIKey == "" {
			return nil, "", fmt.Errorf("-planner deepseek requires DEEPSEEK_API_KEY")
		}
		return p, "deepseek/" + p.Model + " (no fallback)", nil
	case "evidence":
		return agent.EvidencePlanner{}, "evidence (offline)", nil
	case "openai", "legacy":
		p := agent.NewOpenAIPlanner(nil)
		if strings.TrimSpace(p.APIKey) == "" {
			return nil, "", fmt.Errorf("-planner %s requires OPENAI_API_KEY", mode)
		}
		p.LegacyJSON = mode == "legacy"
		return p, mode + "/" + p.Model + " (no fallback)", nil
	default:
		return nil, "", fmt.Errorf("unknown planner: %s", mode)
	}
}

// Keep cluster observations local unless the operator explicitly selects a provider.
func configure(src, ns, pod, dir, mode string) (agent.Target, agent.Planner, string, error) {
	t := agent.Target{Fix: fixtures.Root{Dir: dir}, Namespace: ns, Pod: pod}
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "fixture", "fixtures", "demo", "client-go", "kubectl", "cluster", "k8s", "auto":
		t.Mode = source.ResolveMode(src)
	default:
		return t, nil, "", fmt.Errorf("unknown source %q", src)
	}
	if t.Mode.Live() {
		if err := source.ValidateTarget(ns, pod); err != nil {
			return t, nil, "", err
		}
		if mode == "stub" {
			return t, nil, "", fmt.Errorf("stub only supports fixtures")
		}
		if mode == "auto" {
			mode = "rules"
		}
		if t.Mode == source.ModeClientGo {
			client, err := source.LoadClientGo()
			if err != nil {
				return t, nil, "", err
			}
			t.ClientGo = client
		}
	} else if pod != "" {
		return t, nil, "", fmt.Errorf("-pod requires kubectl or client-go")
	}
	planner, label, err := buildPlanner(mode)
	return t, planner, label, err
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	maxInflight := fs.Int("max-inflight", 4, "maximum concurrent investigations")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	casesPath := fs.String("cases", "testdata/eval/cases.json", "eval cases json")
	webDir := fs.String("web", "web/dist", "built frontend directory (served if it exists)")
	sourceFlag := fs.String("source", envOr("OPS_AGENT_SOURCE", "fixture"), "fixture, client-go, kubectl or auto")
	namespace := fs.String("namespace", "default", "pod namespace")
	pod := fs.String("pod", "", "fixed pod name for live reads")
	timeout := fs.Duration("timeout", 3*time.Minute, "deadline per investigation")
	mode := fs.String("planner", "auto", "auto, rules, evidence, stub, deepseek, openai or legacy")
	learnedDir := fs.String("learned", "data/learned", "learned cases directory")
	_ = fs.Parse(args)

	if *maxInflight < 1 {
		fmt.Fprintln(os.Stderr, "-max-inflight must be positive")
		return 2
	}
	web := *webDir
	if st, err := os.Stat(web); err != nil || !st.IsDir() {
		web = ""
	}
	if *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "-timeout must be positive")
		return 2
	}
	target, planner, label, err := configure(*sourceFlag, *namespace, *pod, *fixDir, *mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	srv := &server.Server{
		Fix:         fixtures.Root{Dir: *fixDir},
		DataDir:     *dataDir,
		EvalDir:     filepath.Join(*dataDir, "eval"),
		CasesPath:   *casesPath,
		Planner:     planner,
		PlannerName: label,
		WebDir:      web,
		SourceMode:  string(target.Mode),
		ClientGo:    target.ClientGo,
		MaxInflight: *maxInflight,
		RunTimeout:  *timeout,
		Namespace:   target.Namespace,
		Pod:         target.Pod,
		LearnedDir:  *learnedDir,
	}
	fmt.Printf("ops-agent serve on http://%s (planner=%s source=%s)\n", *addr, srv.PlannerName, target.Mode)
	if web == "" {
		fmt.Printf("frontend build %s not found; serving API only\n", *webDir)
	}
	httpServer := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	if err := httpServer.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
