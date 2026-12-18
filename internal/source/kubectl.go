package source

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// ExecFunc runs an external command and returns combined-ish stdout.
type ExecFunc func(name string, args ...string) (string, error)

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

func defaultExec(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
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

func (k *Kubectl) needPod(q Query) (string, error) {
	if q.Pod == "" {
		return "", fmt.Errorf("kubectl source: need pod= (or name=)")
	}
	if strings.Contains(q.Pod, "..") || strings.ContainsAny(q.Pod, " \t\n") {
		return "", fmt.Errorf("kubectl source: bad pod %q", q.Pod)
	}
	return q.Pod, nil
}

func (k *Kubectl) PodStatus(q Query) (string, error) {
	pod, err := k.needPod(q)
	if err != nil {
		return "", err
	}
	ns := k.ns(q)
	getOut, err := k.exec()("kubectl", "-n", ns, "get", "pod", pod, "-o", "wide")
	if err != nil {
		return "", fmt.Errorf("get pod: %w", err)
	}
	descOut, err := k.exec()("kubectl", "-n", ns, "describe", "pod", pod)
	if err != nil {
		return getOut + "\n\n(describe failed: " + err.Error() + ")", nil
	}
	return strings.TrimSpace(getOut) + "\n\n" + strings.TrimSpace(descOut), nil
}

func (k *Kubectl) Events(q Query) (string, error) {
	ns := k.ns(q)
	args := []string{"-n", ns, "get", "events", "--sort-by=.lastTimestamp"}
	if q.Pod != "" {
		args = append(args, "--field-selector", "involvedObject.name="+q.Pod)
	}
	out, err := k.exec()("kubectl", args...)
	if err != nil {
		return "", fmt.Errorf("get events: %w", err)
	}
	return out, nil
}

func (k *Kubectl) Log(q Query) (string, error) {
	pod, err := k.needPod(q)
	if err != nil {
		return "", err
	}
	ns := k.ns(q)
	args := []string{"-n", ns, "logs", pod, "--tail=200"}
	if q.Container != "" {
		args = append(args, "-c", q.Container)
	}
	out, err := k.exec()("kubectl", args...)
	if err != nil {
		return "", fmt.Errorf("logs: %w", err)
	}
	if k.MaxLogBytes > 0 && len(out) > k.MaxLogBytes {
		out = out[len(out)-k.MaxLogBytes:]
	}
	return out, nil
}

func (k *Kubectl) Metrics(q Query) (string, error) {
	ns := k.ns(q)
	var parts []string
	if q.Pod != "" {
		out, err := k.exec()("kubectl", "-n", ns, "top", "pod", q.Pod, "--containers")
		if err != nil {
			parts = append(parts, "pod metrics: "+err.Error())
		} else {
			parts = append(parts, strings.TrimSpace(out))
		}
	}
	nodes, err := k.exec()("kubectl", "top", "nodes")
	if err != nil {
		parts = append(parts, "node metrics: "+err.Error())
	} else {
		parts = append(parts, strings.TrimSpace(nodes))
	}
	if len(parts) == 0 {
		return "no metrics available", nil
	}
	return strings.Join(parts, "\n\n"), nil
}
