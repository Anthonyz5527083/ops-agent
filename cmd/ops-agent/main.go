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
	"github.com/Anthonyz5527083/ops-agent/internal/source"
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
	fmt.Fprintf(os.Stderr, `ops-agent — read-only K8s/ops troubleshooting loop

Usage:
  ops-agent run  -case crashloop
  ops-agent run  -input "payment-api CrashLoopBackOff"
  ops-agent run  -source kubectl -input "payment-api restarting" -namespace default -pod payment-api
  ops-agent run  -input "..." -record
  ops-agent eval [-cases testdata/eval/cases.json]
  ops-agent serve [-addr 127.0.0.1:8080]

Modes:
  demo (default): stub planner + fixture cases + LockCase
  model: OPENAI_API_KEY or OPS_AGENT_LLM=openai → free planning
  kubectl: -source kubectl (or auto when kubectl exists and -source auto)

Env:
  OPENAI_API_KEY / OPS_AGENT_LLM=openai   model planner
  OPS_AGENT_MODEL / OPENAI_BASE_URL       optional
  OPS_AGENT_SOURCE                        fixture|kubectl|auto
`)
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	caseID := fs.String("case", "", "fixture case id (crashloop|imagepull|oom|pending|authfail)")
	input := fs.String("input", "", "free-text error / log snippet")
	maxSteps := fs.Int("max-steps", 8, "max plan/tool steps")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	sourceFlag := fs.String("source", envOr("OPS_AGENT_SOURCE", "fixture"), "evidence source: fixture|kubectl|auto")
	namespace := fs.String("namespace", "default", "kubectl namespace (live)")
	pod := fs.String("pod", "", "kubectl pod name (live)")
	record := fs.Bool("record", false, "save learned case under -learned after answer")
	learnedDir := fs.String("learned", "data/learned", "directory for learned cases")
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

	mode := source.ResolveMode(*sourceFlag)
	// Explicit fixture request always wins over auto→kubectl.
	if strings.EqualFold(*sourceFlag, "fixture") || strings.EqualFold(*sourceFlag, "demo") {
		mode = source.ModeFixture
	}

	liveModel := usingModel()
	freePlan := liveModel || mode == source.ModeKubectl

	var caseResolved string
	if freePlan {
		// Hint only when user passed -case. No ResolveCase lock-in.
		caseResolved = *caseID
	} else {
		caseResolved = fixtures.ResolveCase(text, *caseID)
	}

	var src source.Reader
	var err error
	switch mode {
	case source.ModeKubectl:
		k := source.NewKubectl()
		k.DefaultNS = *namespace
		src = k
	default:
		src = source.NewFixture(*fixDir)
		mode = source.ModeFixture
	}
	_ = err

	reg := tools.RegistryFrom(src)
	planner := buildPlanner()
	store := agent.NewStore(*dataDir)

	var available []string
	if mode == source.ModeFixture {
		available, _ = source.NewFixture(*fixDir).ListCases()
	}

	if freePlan && !usingModel() {
		planner = agent.EvidencePlanner{}
	}

	defaultArgs := map[string]string{}
	if *pod != "" {
		defaultArgs["pod"] = *pod
	}
	if *namespace != "" {
		defaultArgs["namespace"] = *namespace
	}
	if mode == source.ModeFixture && caseResolved != "" {
		defaultArgs["case"] = caseResolved
	}

	loop := &agent.Loop{
		Planner:        planner,
		Tools:          reg,
		Store:          store,
		MaxSteps:       *maxSteps,
		LockCase:       !freePlan,
		FreePlan:       freePlan,
		SourceMode:     string(mode),
		AvailableCases: available,
		DefaultArgs:    defaultArgs,
	}
	if *record {
		loop.RecordDir = *learnedDir
	}

	sess := agent.NewSession("", text, caseResolved)
	sess.SourceMode = string(mode)
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !*quiet {
		fmt.Printf("source=%s planner=%s case=%s free_plan=%v session=%s steps=%d\n",
			mode, plannerName(), caseResolved, freePlan, sess.ID, sess.StepsUsed)
		for _, t := range res.Trace {
			fmt.Println(t)
		}
		fmt.Println("---")
	}
	fmt.Println(res.Answer)
	if res.LearnedPath != "" {
		fmt.Printf("\n(learned case saved to %s)\n", res.LearnedPath)
	}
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
	if usingModel() {
		return agent.NewOpenAIPlanner(stub)
	}
	return stub
}

func usingModel() bool {
	llm := strings.ToLower(os.Getenv("OPS_AGENT_LLM"))
	return os.Getenv("OPENAI_API_KEY") != "" || llm == "openai"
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
	sourceFlag := fs.String("source", envOr("OPS_AGENT_SOURCE", "fixture"), "evidence source for /api/run")
	learnedDir := fs.String("learned", "data/learned", "learned cases directory")
	_ = fs.Parse(args)

	web := *webDir
	if st, err := os.Stat(web); err != nil || !st.IsDir() {
		web = ""
	}
	mode := source.ResolveMode(*sourceFlag)
	if strings.EqualFold(*sourceFlag, "fixture") || strings.EqualFold(*sourceFlag, "demo") {
		mode = source.ModeFixture
	}
	srv := &server.Server{
		Fix:         fixtures.Root{Dir: *fixDir},
		DataDir:     *dataDir,
		EvalDir:     filepath.Join(*dataDir, "eval"),
		CasesPath:   *casesPath,
		Planner:     buildPlanner(),
		PlannerName: plannerName(),
		WebDir:      web,
		SourceMode:  string(mode),
		LearnedDir:  *learnedDir,
	}
	fmt.Printf("ops-agent serve on http://%s (planner=%s source=%s)\n", *addr, srv.PlannerName, mode)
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
	if usingModel() {
		return "openai"
	}
	return "stub"
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
