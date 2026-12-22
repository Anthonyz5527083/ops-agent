package main

import (
	"bytes"
	"os"
	"testing"
)

func TestDemoReportsUseCLIClassifier(t *testing.T) {
	got, e := os.ReadFile("../../demo/reports.js")
	if e != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), reports()) {
		t.Fatal("run go generate ./internal/demogen")
	}
}
