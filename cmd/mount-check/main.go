// mount-check consumes existing ops-agent sessions. It never loads kubeconfig,
// invokes a model, shells out, or writes to the target.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	v1 "k8s.io/api/core/v1"
)

type request struct {
	before, after      *agent.Session
	current, baseline  v1.Pod
	confirmUID, marker string
	demo               bool
}

func readJSON(name string, dst any) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	const limit = 4 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || json.Unmarshal(b, dst) != nil {
		return fmt.Errorf("%s 需要单个不超过 4 MiB 的 JSON 对象", name)
	}
	return nil
}

func parse(args []string) (request, error) {
	var r request
	fs := flag.NewFlagSet("mount-check", flag.ContinueOnError)
	fs.BoolVar(&r.demo, "demo", false, "离线回放 testdata/clientgo 的两份快照，清单为模拟数据")
	before := fs.String("before", "", "故障时的 client-go 会话 JSON")
	current := fs.String("current", "", "故障版本的本地 Pod 清单 JSON")
	baseline := fs.String("baseline", "", "已确认可用版本的本地 Pod 清单 JSON")
	after := fs.String("after", "", "可选，变更后的 client-go 会话 JSON")
	fs.StringVar(&r.confirmUID, "confirm-uid", "", "仅在核实同一工作负载确实重建后填入新 UID")
	fs.StringVar(&r.marker, "marker", "", "复核时必填，应用读取挂载成功后输出的固定整行标记")
	if err := fs.Parse(args); err != nil {
		return r, err
	}
	if fs.NArg() != 0 {
		return r, errors.New("参数应使用具名选项")
	}
	if r.demo {
		if fs.NFlag() != 1 {
			return r, errors.New("-demo 不能混用外部输入")
		}
		return demo()
	}
	if *before == "" || *current == "" || *baseline == "" {
		return r, errors.New("需要 -before、-current 和 -baseline，或单独使用 -demo")
	}
	if *after == "" && (r.marker != "" || r.confirmUID != "") {
		return r, errors.New("-marker 和 -confirm-uid 只用于 -after")
	}
	r.before = &agent.Session{}
	if err := readJSON(*before, r.before); err != nil {
		return r, err
	}
	if err := readJSON(*current, &r.current); err != nil {
		return r, err
	}
	if err := readJSON(*baseline, &r.baseline); err != nil {
		return r, err
	}
	if *after != "" {
		if strings.TrimSpace(r.marker) == "" || strings.ContainsAny(r.marker, "\r\n") || len(r.marker) > 120 {
			return r, errors.New("请提供不含换行、最长 120 字节的非空 -marker")
		}
		r.after = &agent.Session{}
		if err := readJSON(*after, r.after); err != nil {
			return r, err
		}
	}
	return r, nil
}

// Run the repository's existing rules against real archived evidence.
// Only the two release declarations and the operator's confirmation are simulated.
func demo() (request, error) {
	replay := func(id string) (*agent.Session, error) {
		target := agent.Target{Fix: fixtures.Root{Dir: "testdata/clientgo"}}
		loop := &agent.Loop{Planner: agent.RulesPlanner{}}
		sess, err := target.Prepare(loop, "", id)
		if err != nil {
			return nil, err
		}
		_, err = loop.Run(context.Background(), sess)
		return sess, err
	}
	var err error
	r := request{demo: true, marker: "mount-ok", confirmUID: "2b30d045-6943-4781-97f5-f56a287259d0"}
	if r.before, err = replay("pending"); err != nil {
		return r, err
	}
	if r.after, err = replay("healthy"); err != nil {
		return r, err
	}
	const example = `{"apiVersion":"v1","kind":"Pod","metadata":{"namespace":"ops-lab","name":"sample"},"spec":{"containers":[{"name":"app","volumeMounts":[{"name":"cfg","mountPath":"/etc/app"}]}],"volumes":[{"name":"cfg","configMap":{"name":"app-config"}}]}}`
	if err = json.Unmarshal([]byte(example), &r.current); err != nil {
		return r, err
	}
	r.baseline = *r.current.DeepCopy()
	r.baseline.Spec.Volumes[0].ConfigMap.Name = "app-config-v1"
	return r, nil
}

func main() {
	req, err := parse(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	result := evaluate(req)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if result.State != "startup_observed" {
		os.Exit(1)
	}
}
