package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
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
  ops-agent run  -case crashloop [-planner auto|rules|stub|deepseek|openai]
  ops-agent run  -input "payment-api CrashLoopBackOff"
  ops-agent eval [-planner stub|rules|deepseek|openai] [-cases file.json]

Env:
  DEEPSEEK_API_KEY / DEEPSEEK_MODEL       -planner deepseek, or OPS_AGENT_LLM=deepseek for run -planner auto
  OPENAI_API_KEY / OPS_AGENT_LLM=openai   optional LLM for run -planner auto (otherwise offline rules)
  OPS_AGENT_MODEL / OPENAI_BASE_URL       optional
`)
}

func cmdRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	mode := fs.String("planner", "auto", "auto (rules or model with rules fallback), rules, stub, deepseek or openai (strict)")
	caseID := fs.String("case", "", "fixture folder name under -fixtures")
	input := fs.String("input", "", "free-text error / log snippet")
	maxSteps := fs.Int("max-steps", 8, "max plan/tool steps")
	dataDir := fs.String("data", "data", "session json directory")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	quiet := fs.Bool("quiet", false, "only print final answer")
	_ = fs.Parse(args)

	text := *input
	if text == "" && *caseID != "" {
		text = "服务实例未就绪，请结合证据判断原因。"
	}
	if text == "" && *caseID == "" {
		fmt.Fprintln(os.Stderr, "need -case or -input")
		return 2
	}
	resolved := fixtures.ResolveCase(text, *caseID)
	if !fixtures.ValidName(resolved) {
		fmt.Fprintln(os.Stderr, "cannot select a fixture, specify a valid -case folder")
		return 2
	}
	planner, label, err := buildPlanner(*mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fix := fixtures.Root{Dir: *fixDir}
	reg := tools.NewRegistry(
		tools.GetPodStatus{Fix: fix},
		tools.GetEvents{Fix: fix},
		tools.ReadLog{Fix: fix},
		tools.GrepError{Fix: fix},
		tools.GetMetrics{Fix: fix},
	)
	store := agent.NewStore(*dataDir)
	loop := &agent.Loop{Planner: planner, Tools: reg, Store: store, MaxSteps: *maxSteps}
	sess := agent.NewSession("", text, resolved)
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(sess.FallbackSteps) > 0 {
		fmt.Fprintf(os.Stderr, "warning: offline planner fallback at steps %v\n", sess.FallbackSteps)
	}
	if !*quiet {
		fmt.Printf("planner=%s case=%s session=%s steps=%d\n", label, resolved, sess.ID, sess.StepsUsed)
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
	mode := fs.String("planner", "stub", "stub, rules (offline), deepseek or openai (requires API key, no fallback)")
	casesPath := fs.String("cases", "", "eval JSON (defaults to cases.json for stub, grounded.json otherwise)")
	fixDir := fs.String("fixtures", "testdata/fixtures", "fixtures root")
	dataDir := fs.String("data", "data/eval", "session dir for eval runs")
	_ = fs.Parse(args)

	if *mode == "auto" {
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
	case "openai":
		p := agent.NewOpenAIPlanner(nil)
		if strings.TrimSpace(p.APIKey) == "" {
			return nil, "", fmt.Errorf("-planner openai requires OPENAI_API_KEY")
		}
		return p, "openai/" + p.Model + " (no fallback)", nil
	default:
		return nil, "", fmt.Errorf("unknown planner: %s", mode)
	}
}
