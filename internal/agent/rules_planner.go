package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// RulesPlanner is a reproducible offline baseline. The host picks the files.
// Matching only sees successful, visible tool output, never case or prompt text.
type RulesPlanner struct{}

type signal struct {
	tool        string
	pattern     *regexp.Regexp
	code        Diagnosis
	cause, next string
}

var signals = []signal{
	{"get_pod_status", regexp.MustCompile(`(?i)^\s*Reason:\s*OOMKilled\s*$`),
		OOMKilled, "容器上次终止的原因为 OOMKilled，需核对内存上限。",
		"对照终止时间的内存用量、容器限制和节点事件，区分容器触限与节点内存压力。"},
	{"get_events", regexp.MustCompile(`(?i)\bFailedScheduling\b.*\bInsufficient cpu\b`),
		InsufficientCPU, "调度失败，节点可分配的 CPU 不足（Insufficient cpu）。",
		"对照 Pod 的 CPU requests 与各节点可分配且尚未被申请的 CPU。"},
	{"get_events", regexp.MustCompile(`(?i)\bFailed(Mount)?\b.*\b(configmap ["']?[a-z0-9._-]+["']? not found)\b`),
		ConfigMissing, "容器启动所需的配置缺失，事件报告 $2。",
		"检查工作负载引用的 ConfigMap 名称、命名空间和键。"},
	{"get_events", regexp.MustCompile(`(?i)Failed to pull image.*\b(pull access denied|manifest unknown)\b`),
		ImagePullFailed, "镜像拉取失败，事件报告 $1。",
		"核对仓库地址、镜像标签和拉取凭证。单条拉取错误未必能区分权限与镜像不存在。"},
	{"get_events", regexp.MustCompile(`(?i)Failed to pull image.*\bconnection refused\b`),
		ImagePullFailed, "镜像拉取失败，连接镜像仓库时收到 connection refused。",
		"核对节点使用的仓库地址、端口及服务监听状态。"},
	{"read_log", regexp.MustCompile(`(?i)\bForbidden\b.*\bUser "(system:serviceaccount:[\w.-]+:[\w.-]+)" cannot get resource "secrets"`),
		SecretForbidden, "Kubernetes API 拒绝了 $1 读取 Secret 的请求。",
		"核对目标命名空间、服务账号和相应的 RoleBinding。"},
	{"read_log", regexp.MustCompile(`(?i)\bForbidden\b.*\b(serviceaccount [\w.:-]+ cannot get secret/[\w.-]+)`),
		SecretForbidden, "服务账号读取 Secret 被拒绝，日志报告 $1。",
		"核对服务账号在目标命名空间内读取该 Secret 的权限。"},
}

func (RulesPlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	if err := ctx.Err(); err != nil {
		return Step{}, err
	}
	// Each observation still costs one step. Only request a batch if it fits.
	if in.SourceMode == "client-go" && len(in.History) == 0 && in.MaxSteps-in.StepIndex >= 3 {
		return Step{Kind: "tool_call", Tool: "get_pod_status", FollowingTools: []string{"get_events", "read_log"}}, nil
	}
	tried := make(map[string]bool)
	for _, o := range in.History {
		tried[o.Tool] = true
	}
	// Check all primary sources before deciding. A missing file should not
	// starve other tools or repeatedly consume the step budget.
	for _, name := range []string{"get_pod_status", "get_events", "read_log"} {
		if !tried[name] {
			return Step{Kind: "tool_call", Tool: name}, nil
		}
	}
	return diagnose(in.History)
}

// A mount warning can remain in the event list after a container starts.
// Only use it as a current blocker when the pod is still waiting for startup.
var waitingForMount = regexp.MustCompile(`(?im)^\s*Reason:\s*(ContainerCreating|PodInitializing)\s*$`)
var mountWarning = regexp.MustCompile(`(?i)\bWarning\s+FailedMount\b`)

func diagnose(history []Observation) (Step, error) {
	waiting := false
	for _, o := range history {
		if o.Tool == "get_pod_status" && o.Err == "" {
			waiting = waitingForMount.MatchString(strings.Join(VisibleLines(o), "\n"))
		}
	}
	var refs []Reference
	var code Diagnosis
	var cause, next string
	hasData := false
	for i, o := range history {
		for j, line := range VisibleLines(o) {
			if strings.TrimSpace(line) == "" {
				continue
			}
			hasData = true
			if o.Tool == "get_events" && !waiting && mountWarning.MatchString(line) {
				continue
			}
			for _, rule := range signals {
				if rule.tool != o.Tool || rule.code == code {
					continue
				}
				match := rule.pattern.FindStringSubmatchIndex(line)
				if match == nil {
					continue
				}
				refs = append(refs, Reference{Observation: i + 1, Line: j + 1})
				if code != "" {
					return groundedAnswer(history, Unknown, "unknown",
						"发现多类故障信号。请按 Pod、容器和时间核对，暂不归因于单一故障。", refs)
				}
				code = rule.code
				cause = string(rule.pattern.ExpandString(nil, rule.cause, line, match))
				next = rule.next
			}
		}
	}
	if !hasData {
		return Step{}, fmt.Errorf("no usable tool observations")
	}
	if code == "" {
		return groundedAnswer(history, Unknown, "unknown",
			"证据不足。请补充终止原因、调度事件或应用错误日志。", nil)
	}
	return groundedAnswer(history, code, cause, cause+"\n"+next, refs)
}
