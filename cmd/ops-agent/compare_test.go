package main

import (
	"testing"
)

func TestCompareRejectsConflictingOrUnboundedFlags(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	for _, args := range [][]string{
		{"-verify", "missing.json", "-live"},
		{"-repeat", "0"}, {"-repeat", "6"}, {"-budget", "-1"}, {"-budget", "32769"},
		{"-live"}, {"-fixtures", "testdata/fixtures"}, {"unexpected"},
	} {
		if cmdCompare(args) == 0 {
			t.Fatalf("unexpected success for %q", args)
		}
	}
}
