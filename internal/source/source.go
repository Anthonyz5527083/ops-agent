package source

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Mode is where tools read evidence from.
type Mode string

const (
	ModeFixture  Mode = "fixture"
	ModeKubectl  Mode = "kubectl"
	ModeClientGo Mode = "client-go"
)

func (m Mode) Live() bool { return m == ModeKubectl || m == ModeClientGo }

// Query is the read target for a tool call.
type Query struct {
	Case      string
	Namespace string
	Pod       string
	Container string
	Path      string
}

// Reader is a read-only evidence source.
type Reader interface {
	Mode() Mode
	PodStatus(ctx context.Context, q Query) (string, error)
	Events(ctx context.Context, q Query) (string, error)
	Log(ctx context.Context, q Query) (string, error)
	Metrics(ctx context.Context, q Query) (string, error)
}

// QueryFromArgs builds a Query from tool args.
func QueryFromArgs(args map[string]string) Query {
	caseID := args["case"]
	if caseID == "" {
		caseID = args["case_id"]
	}
	ns := args["namespace"]
	if ns == "" {
		ns = args["ns"]
	}
	pod := args["pod"]
	if pod == "" {
		pod = args["name"]
	}
	return Query{
		Case:      caseID,
		Namespace: ns,
		Pod:       pod,
		Container: args["container"],
		Path:      args["path"],
	}
}

// ResolveMode keeps client-go opt-in. Auto only checks for kubectl.
func ResolveMode(requested string) Mode {
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case "client-go":
		return ModeClientGo
	case "kubectl", "k8s", "cluster":
		return ModeKubectl
	case "fixture", "fixtures", "demo":
		return ModeFixture
	default:
		if KubectlAvailable() {
			return ModeKubectl
		}
		return ModeFixture
	}
}

// KubectlAvailable reports whether a kubectl binary is on PATH.
func KubectlAvailable() bool {
	_, err := exec.LookPath("kubectl")
	return err == nil
}

// NewReader builds a Reader for the mode.
func NewReader(mode Mode, fixDir string, kubectl *Kubectl, client *ClientGo) (Reader, error) {
	switch mode {
	case ModeClientGo:
		if client == nil {
			return nil, fmt.Errorf("client-go is not configured")
		}
		return &podReader{client: client}, nil
	case ModeKubectl:
		k := kubectl
		if k == nil {
			k = NewKubectl()
		}
		return k, nil
	case ModeFixture:
		return NewFixture(fixDir), nil
	default:
		return nil, fmt.Errorf("unknown source mode %q", mode)
	}
}
