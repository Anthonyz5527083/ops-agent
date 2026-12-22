// kubectl-why performs a bounded, read-only Pod investigation.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/Anthonyz5527083/ops-agent/internal/knowledge"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"github.com/Anthonyz5527083/ops-agent/internal/why"
	"github.com/spf13/pflag"
	v1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/tools/clientcmd"
)

const usage = `kubectl why POD [-n NAMESPACE] [--context NAME] [--kubeconfig PATH]
            [--lang en|zh] [-o text|json] [--history knowledge.json] [--timeout 15s]
kubectl why --demo mount|oom|exit137|image

Reads the named Pod and its warning events. No writes, logs, model calls or secret reads.
Use a trusted kubeconfig. Read the local history export only for its original cluster.
`

type options struct {
	namespace, context, kubeconfig, format, lang, demo, history string
	timeout                                                     time.Duration
}

func run(args []string, w io.Writer) error {
	var o options
	f := pflag.NewFlagSet("why", pflag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVarP(&o.namespace, "namespace", "n", "", "")
	f.StringVar(&o.context, "context", "", "")
	f.StringVar(&o.kubeconfig, "kubeconfig", "", "")
	f.StringVar(&o.lang, "lang", "en", "")
	f.StringVarP(&o.format, "output", "o", "text", "")
	f.StringVar(&o.demo, "demo", "", "")
	f.StringVar(&o.history, "history", "", "")
	f.DurationVar(&o.timeout, "timeout", 15*time.Second, "")
	help := f.BoolP("help", "h", false, "")
	if err := f.Parse(args); err != nil {
		return errors.New("invalid arguments, see kubectl why --help")
	}
	if *help {
		_, e := io.WriteString(w, usage)
		return e
	}
	if o.format != "text" && o.format != "json" || o.lang != "en" && o.lang != "zh" || o.timeout <= 0 || o.timeout > 2*time.Minute {
		return errors.New("use -o text|json, --lang en|zh and timeout (0s, 2m]")
	}
	var r why.Report
	var err error
	if o.demo != "" {
		if f.NArg() != 0 || o.namespace != "" || o.context != "" || o.kubeconfig != "" || o.history != "" {
			return errors.New("demo mode cannot be combined with a live target or history")
		}
		r, err = why.Example(o.demo, o.lang == "zh")
	} else {
		if f.NArg() != 1 {
			return errors.New(usage)
		}
		r, err = live(o, f.Arg(0))
	}
	if err != nil {
		return err
	}
	if o.history != "" {
		library, e := readLibrary(o.history, r.Namespace)
		if e != nil {
			return e
		}
		match := library.Match(knowledge.Query{Kind: r.Kind, Source: "pod", Signature: r.Signature, Target: r.Pod, Node: r.Node, At: time.Now().UTC()})
		r.History = &match
	}
	if o.format == "json" {
		return json.NewEncoder(w).Encode(r)
	}
	label := func(en, zh string) string {
		if o.lang == "zh" {
			return zh
		}
		return en
	}
	if o.demo != "" {
		fmt.Fprintln(w, label("DEMO · synthetic input", "演练 · 合成样例"))
	}
	fmt.Fprintf(w, "%s/%s  ·  %s  ·  %s %d\n%s\n", r.Namespace, r.Pod, r.Kind, label("restarts", "重启"), r.Restarts, r.Summary)
	for _, line := range r.Evidence {
		fmt.Fprintf(w, "  • %s\n", line)
	}
	fmt.Fprintf(w, "%s  %s\n", label("Next", "建议"), r.Next)
	if r.History != nil {
		fmt.Fprintf(w, "%s  %d\n", label("Similar recoveries in 30 days", "近 30 天相似复验"), r.History.Total)
		for _, e := range r.History.Recent {
			action := strings.TrimSpace(e.Action + " " + e.Note)
			if action == "" {
				action = label("No recorded fix", "未记录修复动作")
			}
			fmt.Fprintf(w, "  • %s  %s  %s\n", e.ResolvedAt.UTC().Format(time.DateOnly), e.Target, action)
		}
	}
	return nil
}

func readLibrary(path, ns string) (knowledge.Library, error) {
	var lib knowledge.Library
	file, err := os.Open(path)
	if err != nil {
		return lib, errors.New("cannot open knowledge export")
	}
	defer file.Close()
	b, err := io.ReadAll(io.LimitReader(file, (8<<20)+1))
	if err != nil || len(b) > 8<<20 || json.Unmarshal(b, &lib) != nil || lib.Version != knowledge.Version || lib.Namespace != ns || lib.Entries == nil {
		return lib, errors.New("invalid knowledge export or wrong namespace")
	}
	seen := map[string]bool{}
	for _, item := range lib.Entries {
		if item.ID == "" || seen[item.ID] || item.Target == "" || item.Kind == "" || (item.Source != "pod" && item.Source != "sensor" && item.Source != "simulated") || item.ResolvedAt.IsZero() || strings.TrimSpace(item.Proof) == "" || item.Seconds < 0 {
			return lib, errors.New("duplicate or incomplete knowledge entry")
		}
		seen[item.ID] = true
		if strings.IndexFunc(item.ID+item.Kind+item.Target+item.Node+item.Proof+item.Signature+item.Action+item.Note, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
			return lib, errors.New("control characters in knowledge export")
		}
	}
	return lib, nil
}

func live(o options, name string) (why.Report, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = o.kubeconfig
	loading := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: o.context})
	var empty why.Report
	ns := o.namespace
	if ns == "" {
		var err error
		ns, _, err = loading.Namespace()
		if err != nil {
			return empty, errors.New("cannot resolve kubeconfig namespace")
		}
	}
	if err := source.ValidateTarget(ns, name); err != nil {
		return empty, errors.New("invalid namespace or Pod name")
	}
	cfg, err := loading.ClientConfig()
	if err != nil {
		return empty, errors.New("check kubeconfig and selected context")
	}
	if cfg.TLSClientConfig.Insecure {
		return empty, errors.New("refusing a kubeconfig that skips TLS verification")
	}
	cfg.Timeout = o.timeout
	k, err := core.NewForConfig(cfg)
	if err != nil {
		return empty, errors.New("cannot create Kubernetes client")
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()
	return inspect(ctx, k, ns, name, o.lang == "zh")
}
func inspect(ctx context.Context, k core.CoreV1Interface, ns, name string, zh bool) (why.Report, error) {
	var empty why.Report
	pods := k.Pods(ns)
	p, err := pods.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return empty, errors.New("pod not found in the selected namespace")
		}
		if apierrors.IsForbidden(err) {
			return empty, errors.New("permission denied: get pods")
		}
		return empty, errors.New("cannot read Pod, check context, credentials and API connectivity")
	}
	if p.UID == "" || p.Namespace != ns || p.Name != name {
		return empty, errors.New("unexpected pod identity")
	}
	selector := fields.Set{"involvedObject.kind": "Pod", "involvedObject.name": name, "involvedObject.uid": string(p.UID), "type": "Warning"}.AsSelector()
	opts := meta.ListOptions{FieldSelector: selector.String(), Limit: 200}
	var warnings []v1.Event
	partial := true
	for page := 0; page < 5; page++ {
		events, e := k.Events(ns).List(ctx, opts)
		if e != nil {
			break
		}
		warnings = append(warnings, events.Items...)
		if events.Continue == "" {
			partial = false
			break
		}
		if opts.Continue == events.Continue {
			break
		}
		opts.Continue = events.Continue
	}
	current, err := pods.Get(ctx, name, meta.GetOptions{})
	if err != nil || current.UID != p.UID || current.Name != name || current.Namespace != ns {
		return empty, errors.New("cannot confirm original Pod UID, retry")
	}
	return why.Explain(current, warnings, partial, zh), nil
}
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
