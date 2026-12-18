package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/Anthonyz5527083/ops-agent/internal/experiment"
)

func cmdCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	var cfg experiment.Config
	verify := fs.String("verify", "", "offline audit of a completed report.json")
	fs.BoolVar(&cfg.Live, "live", false, "send frozen v1 inputs to DeepSeek Flash (billable) for A/B/C plus offline rules")
	fs.IntVar(&cfg.Repeat, "repeat", 2, "repetitions per incident per arm (2..5)")
	fs.IntVar(&cfg.Budget, "budget", 6144, "total token ceiling per incident, arm and repetition")
	root := fs.String("out", "data/compare", "parent directory for a new report")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected argument")
		return 2
	}
	if *verify != "" {
		if cfg.Live {
			fmt.Fprintln(os.Stderr, "-verify cannot be combined with -live")
			return 2
		}
		n, err := experiment.Verify(*verify)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("Verified %d trials against frozen v1 data and recorded usage (offline).\n", n)
		return 0
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if cfg.Live {
		fmt.Println("Live A/B/C and rules · DeepSeek Flash · billable · no fallback")
	} else {
		fmt.Println("Offline rules only · use -live for a billable comparison")
	}
	dir, err := experiment.Run(ctx, cfg, *root, func(row experiment.Row) {
		fmt.Printf("round=%d id=%s arm=%s prediction=%s correct=%v tokens=%d ms=%.1f failure=%s\n", row.Round, row.ID, row.Arm, row.Predicted, row.Correct, row.Tokens, row.ElapsedMS, row.Failure)
	})
	if dir != "" {
		fmt.Println("reports:", dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
