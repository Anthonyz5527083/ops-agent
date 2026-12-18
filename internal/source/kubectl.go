package source

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// ExecFunc runs an external command and returns combined-ish stdout.
type ExecFunc func(ctx context.Context, name string, args ...string) (string, error)

// Kubectl reads live cluster state with read-only kubectl verbs.
type Kubectl struct {
	Exec        ExecFunc
	DefaultNS   string
	MaxLogBytes int
}

func NewKubectl() *Kubectl {
	return &Kubectl{
		Exec:        defaultExec,
		DefaultNS:   "default",
		MaxLogBytes: 32 * 1024,
	}
}

func defaultExec(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := stdout.String()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if out != "" {
			return "", fmt.Errorf("%s\n%s", msg, strings.TrimSpace(out))
		}
		return "", fmt.Errorf("%s", msg)
	}
	return out, nil
}

func (k *Kubectl) Mode() Mode { return ModeKubectl }

func (k *Kubectl) exec() ExecFunc {
	if k.Exec != nil {
		return k.Exec
	}
	return defaultExec
}

func (k *Kubectl) ns(q Query) string {
	if q.Namespace != "" {
		return q.Namespace
	}
	if k.DefaultNS != "" {
		return k.DefaultNS
	}
	return "default"
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")

// ValidateTarget excludes flags, wildcards and field-selector expressions.
func ValidateTarget(namespace, pod string) error {
	if len(namespace) > 63 || !dnsLabel.MatchString(namespace) {
		return fmt.Errorf("cluster source: invalid namespace")
	}
	if pod == "" || len(pod) > 253 {
		return fmt.Errorf("cluster source: specify a valid -pod")
	}
	for _, part := range strings.Split(pod, ".") {
		if len(part) > 63 || !dnsLabel.MatchString(part) {
			return fmt.Errorf("cluster source: invalid pod name")
		}
	}
	return nil
}

func (k *Kubectl) needPod(q Query) (string, error) {
	if q.Pod == "" {
		return "", fmt.Errorf("kubectl source: need pod= (or name=)")
	}
	if ValidateTarget(k.ns(q), q.Pod) != nil {
		return "", fmt.Errorf("kubectl source: bad pod %q", q.Pod)
	}
	return q.Pod, nil
}

func (k *Kubectl) PodStatus(ctx context.Context, q Query) (string, error) {
	pod, err := k.needPod(q)
	if err != nil {
		return "", err
	}
	ns := k.ns(q)
	getOut, err := k.exec()(ctx, "kubectl", "-n", ns, "get", "pod", pod, "-o", "wide")
	if err != nil {
		return "", fmt.Errorf("get pod: %w", err)
	}
	descOut, err := k.exec()(ctx, "kubectl", "-n", ns, "describe", "pod", pod)
	if err != nil {
		return getOut + "\n\n(describe failed: " + err.Error() + ")", nil
	}
	return strings.TrimSpace(getOut) + "\n\n" + strings.TrimSpace(descOut), nil
}

func (k *Kubectl) Events(ctx context.Context, q Query) (string, error) {
	ns := k.ns(q)
	args := []string{"-n", ns, "get", "events", "--sort-by=.lastTimestamp"}
	if q.Pod != "" {
		args = append(args, "--field-selector", "involvedObject.name="+q.Pod)
	}
	out, err := k.exec()(ctx, "kubectl", args...)
	if err != nil {
		return "", fmt.Errorf("get events: %w", err)
	}
	return out, nil
}

func (k *Kubectl) Log(ctx context.Context, q Query) (string, error) {
	pod, err := k.needPod(q)
	if err != nil {
		return "", err
	}
	ns := k.ns(q)
	args := []string{"-n", ns, "logs", pod, "--tail=200"}
	if q.Container != "" {
		args = append(args, "-c", q.Container)
	}
	out, err := k.exec()(ctx, "kubectl", args...)
	if err != nil {
		return "", fmt.Errorf("logs: %w", err)
	}
	if k.MaxLogBytes > 0 && len(out) > k.MaxLogBytes {
		out = out[len(out)-k.MaxLogBytes:]
	}
	return out, nil
}

func (k *Kubectl) Metrics(ctx context.Context, q Query) (string, error) {
	ns := k.ns(q)
	var parts []string
	haveMetrics := false
	if q.Pod != "" {
		out, err := k.exec()(ctx, "kubectl", "-n", ns, "top", "pod", q.Pod, "--containers")
		if err != nil {
			parts = append(parts, "pod metrics: "+err.Error())
		} else {
			haveMetrics = strings.TrimSpace(out) != ""
			parts = append(parts, strings.TrimSpace(out))
		}
	}
	nodes, err := k.exec()(ctx, "kubectl", "top", "nodes")
	if err != nil {
		parts = append(parts, "node metrics: "+err.Error())
	} else {
		haveMetrics = haveMetrics || strings.TrimSpace(nodes) != ""
		parts = append(parts, strings.TrimSpace(nodes))
	}
	if !haveMetrics {
		return "", fmt.Errorf("no metrics available: %s", strings.Join(parts, " / "))
	}
	return strings.Join(parts, "\n\n"), nil
}
