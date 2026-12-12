package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/server"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		os.Exit(cmdRun(os.Args[2:]))
	case "eval":
		os.Exit(cmdEval(os.Args[2:]))
	case "serve":
		os.Exit(cmdServe(os.Args[2:]))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `ops-agent — read-only K8s/ops troubleshooting loop (fixture-backed demo)

Usage:
  ops-agent run  -case crashloop
  ops-agent run  -input "payment-api CrashLoopBackOff"
  ops-agent eval [-cases testdata/eval/cases.json]
  ops-agent serve [-addr 127.0.0.1:8080]   HTTP API + web UI

Env:
  OPENAI_API_KEY / OPS_AGENT_LLM=openai   optional LLM planner (default: stub, offline)
  OPS_AGENT_MODEL / OPENAI_BASE_URL       optional
`)
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	caseID := fs.String("case", "", "fixture case id (crashloop|imagepull|oom|pending|authfail)")
	input := fs.String("input", "", "free-text error / log snippet")
	maxSteps := fs.Int("max-steps", 8, "max plan/tool steps")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	quiet := fs.Bool("quiet", false, "only print final answer")
	_ = fs.Parse(args)

	text := *input
	if text == "" && *caseID != "" {
		text = defaultInput(*caseID)
	}
	if text == "" && *caseID == "" {
		fmt.Fprintln(os.Stderr, "need -case or -input")
		return 2
	}
	resolved := fixtures.ResolveCase(text, *caseID)
	fix := fixtures.Root{Dir: *fixDir}
	reg := tools.NewRegistry(
		tools.GetPodStatus{Fix: fix},
		tools.GetEvents{Fix: fix},
		tools.ReadLog{Fix: fix},
		tools.GrepError{Fix: fix},
		tools.GetMetrics{Fix: fix},
	)
	planner := buildPlanner()
	store := agent.NewStore(*dataDir)
	loop := &agent.Loop{Planner: planner, Tools: reg, Store: store, MaxSteps: *maxSteps}
	sess := agent.NewSession("", text, resolved)
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !*quiet {
		fmt.Printf("case=%s session=%s steps=%d\n", resolved, sess.ID, sess.StepsUsed)
		for _, t := range res.Trace {
			fmt.Println(t)
		}
		fmt.Println("---")
	}
	fmt.Println(res.Answer)
	fmt.Printf("\n(session saved to %s/%s.json)\n", *dataDir, sess.ID)
	return 0
}

func cmdEval(args []string) int {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	casesPath := fs.String("cases", "testdata/eval/cases.json", "eval cases json")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	dataDir := fs.String("data", "data/eval", "session dir for eval runs")
	_ = fs.Parse(args)

	cases, err := eval.LoadCases(*casesPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	rep, err := eval.Run(context.Background(), cases, fixtures.Root{Dir: *fixDir}, *dataDir)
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

func buildPlanner() agent.Planner {
	stub := agent.StubPlanner{}
	llm := strings.ToLower(os.Getenv("OPS_AGENT_LLM"))
	if os.Getenv("OPENAI_API_KEY") != "" || llm == "openai" {
		return agent.NewOpenAIPlanner(stub)
	}
	return stub
}

func defaultInput(caseID string) string {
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

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	casesPath := fs.String("cases", "testdata/eval/cases.json", "eval cases json")
	webDir := fs.String("web", "web/dist", "built frontend directory (served if it exists)")
	_ = fs.Parse(args)

	web := *webDir
	if st, err := os.Stat(web); err != nil || !st.IsDir() {
		web = ""
	}
	srv := &server.Server{
		Fix:         fixtures.Root{Dir: *fixDir},
		DataDir:     *dataDir,
		EvalDir:     filepath.Join(*dataDir, "eval"),
		CasesPath:   *casesPath,
		Planner:     buildPlanner(),
		PlannerName: plannerName(),
		WebDir:      web,
	}
	fmt.Printf("ops-agent serve on http://%s (planner=%s)\n", *addr, srv.PlannerName)
	if web == "" {
		fmt.Printf("frontend build %s not found; serving API only\n", *webDir)
	}
	if err := http.ListenAndServe(*addr, srv.Handler()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func plannerName() string {
	llm := strings.ToLower(os.Getenv("OPS_AGENT_LLM"))
	if os.Getenv("OPENAI_API_KEY") != "" || llm == "openai" {
		return "openai"
	}
	return "stub"
}
