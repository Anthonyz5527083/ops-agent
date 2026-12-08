package agent

import (
	"context"
	"fmt"
	"strings"
)

// StubPlanner is a deterministic offline planner keyed by fixture case.
// No network, no API key. Enough for demo + eval.
type StubPlanner struct{}

func (StubPlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	_ = ctx
	called := map[string]bool{}
	for _, n := range in.ToolsCalled {
		called[n] = true
	}
	// failures: retry once; for read_log, fix a bad path so the retry succeeds
	if len(in.History) > 0 {
		last := in.History[len(in.History)-1]
		if last.Err != "" && last.Attempt < 2 {
			args := cloneArgs(last.Args)
			if last.Tool == "read_log" {
				args["path"] = "app.log"
			}
			return Step{Kind: "tool_call", Tool: last.Tool, Args: args}, nil
		}
	}

	seq := sequenceFor(in.CaseID)
	for _, name := range seq {
		if called[name] {
			continue
		}
		args := map[string]string{"case": in.CaseID}
		// deliberate first miss on crashloop read_log so the loop exercises retry
		if name == "read_log" && in.CaseID == "crashloop" && in.FailCounts["read_log"] == 0 {
			args["path"] = "missing.log"
		}
		return Step{
			Kind: "tool_call",
			Tool: name,
			Args: args,
		}, nil
	}
	return answerFor(in.CaseID, in), nil
}

func sequenceFor(caseID string) []string {
	switch caseID {
	case "crashloop":
		return []string{"get_pod_status", "get_events", "read_log", "grep_error"}
	case "imagepull":
		return []string{"get_pod_status", "get_events", "grep_error"}
	case "oom":
		return []string{"get_pod_status", "get_events", "get_metrics", "read_log", "grep_error"}
	case "pending":
		return []string{"get_pod_status", "get_events", "get_metrics", "grep_error"}
	case "authfail":
		return []string{"get_pod_status", "read_log", "grep_error", "get_events"}
	default:
		return []string{"get_pod_status", "get_events", "read_log", "grep_error"}
	}
}

func answerFor(caseID string, in PlanInput) Step {
	switch caseID {
	case "crashloop":
		return Step{
			Kind:  "answer",
			Cause: "CrashLoopBackOff：容器起不来，根因是缺失的 configmap payment-config（DB_DSN 没挂上），exit code 1",
			Answer: joinAnswer(
				"结论：CrashLoopBackOff，锅在配置而不是镜像。",
				"证据：pod_status 显示 Last State=Error exit=1；events 有 configmap \"payment-config\" not found；日志 fatal refusing to start without DB_DSN。",
				"建议（只读核对，别直接改生产）：",
			),
			Commands: []string{
				"kubectl -n default get pod payment-api-7d9f8b-xk2nq -o yaml | head",
				"kubectl -n default get configmap payment-config",
				"kubectl -n default describe pod payment-api-7d9f8b-xk2nq | sed -n '/Events/,+20p'",
			},
		}
	case "imagepull":
		return Step{
			Kind:  "answer",
			Cause: "ImagePullBackOff：镜像 registry.example/checkout:2.0.0 拉不下来（pull access denied / manifest unknown）",
			Answer: joinAnswer(
				"结论：ImagePullBackOff，容器根本没起来，不是业务逻辑崩了。",
				"证据：events 连续 Failed to pull image + ErrImagePull；pod_status Image=registry.example/checkout:2.0.0，无 Image ID。",
				"建议：",
			),
			Commands: []string{
				"kubectl -n default describe pod checkout-5c6d7-abc12 | sed -n '/Events/,+25p'",
				"kubectl -n default get deploy checkout -o jsonpath='{.spec.template.spec.containers[*].image}{\"\\n\"}'",
			},
		}
	case "oom":
		return Step{
			Kind:  "answer",
			Cause: "OOMKilled：batch-worker 内存顶到 512Mi limit，cgroup OOM killer 杀掉进程（exit 137）",
			Answer: joinAnswer(
				"结论：OOMKilled，limit 512Mi 太紧（或 batch 一次吃太多）。",
				"证据：Last State=OOMKilled exit=137；events 有 Memory cgroup out of memory；metrics 511Mi / 512Mi。",
				"建议：",
			),
			Commands: []string{
				"kubectl -n default get pod batch-worker-0 -o jsonpath='{.status.containerStatuses[0].lastState}{\"\\n\"}'",
				"kubectl -n default top pod batch-worker-0",
				"kubectl -n default get pod batch-worker-0 -o jsonpath='{.spec.containers[0].resources}{\"\\n\"}'",
			},
		}
	case "pending":
		return Step{
			Kind:  "answer",
			Cause: "Pending / FailedScheduling：0/3 nodes available，Insufficient cpu（请求 8 核）",
			Answer: joinAnswer(
				"结论：Pod 还在 Pending，调度不上去，不是 CrashLoop。",
				"证据：events FailedScheduling Insufficient cpu；metrics 三台节点剩余都 < 8 核。",
				"建议：",
			),
			Commands: []string{
				"kubectl get pod ml-train-0 -o yaml | sed -n '/requests:/,/limits:/p'",
				"kubectl describe nodes | grep -A6 'Allocated resources'",
			},
		}
	case "authfail":
		return Step{
			Kind:  "answer",
			Cause: "上游 401 Unauthorized + RBAC Forbidden：serviceaccount orders-reader 读不了 secret/partner-token",
			Answer: joinAnswer(
				"结论：服务在跑但就绪失败，锅在凭证 / RBAC，不是 CPU。",
				"证据：日志 upstream 401 invalid_token，refresh 时 403 cannot get secret/partner-token；readiness 503。",
				"建议：",
			),
			Commands: []string{
				"kubectl -n default auth can-i get secret/partner-token --as=system:serviceaccount:default:orders-reader",
				"kubectl -n default describe sa orders-reader",
			},
		}
	default:
		return Step{
			Kind:   "answer",
			Cause:  "未能归类到已知 fixture，只能根据已收集证据给个粗结论",
			Answer: fmt.Sprintf("输入未命中内置剧本。case=%s tools=%v", caseID, in.ToolsCalled),
		}
	}
}

func joinAnswer(parts ...string) string {
	return strings.Join(parts, "\n")
}

func cloneArgs(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
