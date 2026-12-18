package experiment

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

// Fixed peak rates make separate runs comparable. See docs/EXPERIMENT.md.
type Pricing struct {
	Hit    float64 `json:"cached_input"`
	Miss   float64 `json:"uncached_input"`
	Output float64 `json:"output"`
}

var flashPeak = Pricing{Hit: 0.04, Miss: 2, Output: 8}

func (p Pricing) price(u agent.ModelUsage) float64 {
	return (float64(u.CacheHits)*p.Hit + float64(u.PromptTokens-u.CacheHits)*p.Miss + float64(u.CompletionTokens)*p.Output) / 1e6
}

// Store denominators as well as rates. An invalid answer is never an abstention.
type Summary struct {
	Arm            agent.Arm `json:"arm"`
	Total          int       `json:"total"`
	Correct        int       `json:"correct"`
	Accuracy       float64   `json:"accuracy"`
	Negatives      int       `json:"expected_unknown"`
	FalseAlarms    int       `json:"false_positives"`
	FPR            *float64  `json:"false_positive_rate"`
	Abstained      int       `json:"correct_abstentions"`
	AbstentionRate *float64  `json:"correct_abstention_rate"`
	Errors         int       `json:"invalid_runs"`
	Cited          int       `json:"citation_passed"`
	Checks         int       `json:"citation_required"`
	Calls          int       `json:"calls"`
	Tokens         int       `json:"total_tokens"`
	Prompt         int       `json:"prompt_tokens"`
	Completion     int       `json:"completion_tokens"`
	Cost           float64   `json:"estimated_cny"`
	P50            float64   `json:"p50_ms"`
	P95            float64   `json:"p95_ms"`
}

type Pair struct {
	ID          string `json:"id"`
	Round       int    `json:"round"`
	A           bool   `json:"a_correct"`
	B           bool   `json:"b_correct"`
	C           bool   `json:"c_correct"`
	Regression  string `json:"b_right_c_wrong,omitempty"`
	LostSupport string `json:"b_supported_c_not,omitempty"`
}

func (r *Report) summarize() {
	r.Summary = nil
	r.Pairs = nil
	type id struct {
		name  string
		round int
	}
	paired := map[id]map[agent.Arm]Row{}
	for _, arm := range []agent.Arm{agent.Direct, agent.Fixed, agent.Autonomous, agent.Baseline} {
		s := Summary{Arm: arm}
		var latency []float64
		for _, row := range r.Rows {
			if row.Arm != arm {
				continue
			}
			s.Total++
			if row.Correct {
				s.Correct++
			}
			if !row.Predicted.Valid() {
				s.Errors++
			}
			if row.Expected == agent.Unknown {
				s.Negatives++
				if row.Correct {
					s.Abstained++
				} else if row.Predicted.Valid() {
					s.FalseAlarms++
				}
			}
			if row.Supported != nil {
				s.Checks++
				if *row.Supported {
					s.Cited++
				}
			}
			latency = append(latency, row.ElapsedMS)
			for _, u := range row.Usage {
				s.Prompt += u.PromptTokens
				s.Completion += u.CompletionTokens
			}
			s.Calls += row.Calls
			s.Cost += row.Cost
			s.Tokens += row.Tokens
			k := id{row.ID, row.Round}
			if paired[k] == nil {
				paired[k] = map[agent.Arm]Row{}
			}
			paired[k][arm] = row
		}
		if s.Total == 0 {
			continue
		}
		s.Accuracy = float64(s.Correct) / float64(s.Total)
		if s.Negatives > 0 {
			fp, tn := float64(s.FalseAlarms)/float64(s.Negatives), float64(s.Abstained)/float64(s.Negatives)
			s.FPR = &fp
			s.AbstentionRate = &tn
		}
		slices.Sort(latency)
		s.P50 = latency[(s.Total*50-1)/100]
		s.P95 = latency[(s.Total*95-1)/100]
		r.Summary = append(r.Summary, s)
	}
	for _, row := range r.Rows {
		if row.Arm != agent.Direct {
			continue
		}
		group := paired[id{row.ID, row.Round}]
		b, okB := group[agent.Fixed]
		c, okC := group[agent.Autonomous]
		if !okB || !okC {
			continue
		}
		p := Pair{ID: row.ID, Round: row.Round, A: row.Correct, B: b.Correct, C: c.Correct}
		if b.Correct && !c.Correct {
			p.Regression = c.Failure
		}
		if b.passed() && !c.passed() && c.Correct {
			p.LostSupport = c.Failure
		}
		r.Pairs = append(r.Pairs, p)
	}
}

func rate(num, den int) string {
	if den == 0 {
		return "—"
	}
	return fmt.Sprintf("%d/%d (%.1f%%)", num, den, 100*float64(num)/float64(den))
}

func (r Report) markdown() string {
	var b strings.Builder
	status := "未完成"
	if r.Complete {
		status = "完成"
	}
	fmt.Fprintf(&b, "# Ops Agent 对照实验\n\n%s · %d/%d 条记录 · 每例 %d 轮 · %s UTC\n\n", status, len(r.Rows), r.Planned, r.Repeat, r.Started.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "留出集 v1 SHA-256 `%s`\n\n", r.Dataset)
	if r.Live {
		fmt.Fprintf(&b, "请求模型 `%s`，返回模型 `%s`，温度 %.1f，关闭思考和回退。每组每例每轮上限 %d tokens，单次生成上限 %d，最多 %d 步。\n\n", r.Requested, r.Model, r.Temperature, r.Budget, r.MaxOutput, r.Steps)
		fmt.Fprintf(&b, "A 只看告警，B 一次读取状态、事件、日志，C 自主取证。rules 是离线基线。记录到 %d 个后端指纹。\n\n", len(r.Fingerprints))
		if len(r.Fingerprints) != 1 {
			fmt.Fprint(&b, "**版本提示** 后端指纹缺失或不唯一，无法确认所有请求使用同一后端配置。\n\n")
		}
	} else {
		fmt.Fprint(&b, "仅运行离线规则，未调用模型。\n\n")
	}
	fmt.Fprint(&b, "|组|正确率|误报率|正确拒答率|引用达标|无效|P50 / P95 ms|请求|Tokens|估算元|\n|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range r.Summary {
		fmt.Fprintf(&b, "|%s|%s|%s|%s|%s|%d|%.2f / %.2f|%d|%d|%.6f|\n", s.Arm, rate(s.Correct, s.Total), rate(s.FalseAlarms, s.Negatives), rate(s.Abstained, s.Negatives), rate(s.Cited, s.Checks), s.Errors, s.P50, s.P95, s.Calls, s.Tokens, s.Cost)
	}
	fmt.Fprint(&b, "\n误报和正确拒答的分母均为预期 unknown 的试次。无效输出计错。引用达标单独计分。按固定高峰单价估算，实际费用以服务商账单为准。重复试次共享样例，不能当作独立样本。\n")
	if len(r.Pairs) > 0 {
		var ba, ab, cb, bc int
		var losses []string
		for _, p := range r.Pairs {
			if p.B && !p.A {
				ba++
			}
			if p.A && !p.B {
				ab++
			}
			if p.C && !p.B {
				cb++
			}
			if p.B && !p.C {
				bc++
				losses = append(losses, fmt.Sprintf("%s 第 %d 轮 · %s", p.ID, p.Round, p.Regression))
			}
			if p.LostSupport != "" {
				losses = append(losses, fmt.Sprintf("%s 第 %d 轮 · 诊断正确但引用退步 · %s", p.ID, p.Round, p.LostSupport))
			}
		}
		fmt.Fprintf(&b, "\n## 同一案例、同一轮配对\n\n共 %d 对。B 比 A 多答对 %d 次、少答对 %d 次。C 比 B 多答对 %d 次、少答对 %d 次。\n", len(r.Pairs), ba, ab, cb, bc)
		if len(losses) > 0 {
			fmt.Fprintf(&b, "\n### C 相比 B 退步的试次\n\n- %s\n", strings.Join(losses, "\n- "))
		}
	}
	fmt.Fprint(&b, "\n## 逐例结果\n\n|样例|轮|组|预期|实际|引用|失败归因|工具顺序|ms|Tokens|估算元|\n|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, t := range r.Rows {
		support := "—"
		if t.Supported != nil {
			support = "未通过"
			if *t.Supported {
				support = "通过"
			}
		}
		fmt.Fprintf(&b, "|%s|%d|%s|%s|%s|%s|%s|%s|%.2f|%d|%.6f|\n", t.ID, t.Round, t.Arm, t.Expected, t.Predicted, support, t.Failure, strings.Join(t.Tools, " → "), t.ElapsedMS, t.Tokens, t.Cost)
	}
	return b.String()
}

func (r *Report) write(dir string) error {
	r.summarize()
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	for name, body := range map[string][]byte{"report.json": data, "report.md": []byte(r.markdown())} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p+".tmp", body, 0600); err != nil {
			return err
		}
		if err := os.Rename(p+".tmp", p); err != nil {
			return err
		}
	}
	return nil
}
