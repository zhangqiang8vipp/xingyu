package mcp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xingyu/engine/internal/workflowtpl"
)

// Rendered workflow-run bounds. Template authoring (workflowtpl.NormalizeDefinition)
// caps the raw template text at 4000 runes per prompt / 500 runes per gate question
// and 32 KiB for the whole definition, but rendering replaces each placeholder with a
// caller-supplied variable value of up to 4000 runes. Repeating a placeholder inside
// one prompt can therefore expand a small template into a multi-megabyte task card
// body and bypass the room post limits. renderWorkflowRunSteps enforces the authored
// bounds again on the expanded text, plus the 64 KiB room-post body cap, before
// StartWorkflowRun writes any workflow run, task card or gate row.
const (
	workflowRunRenderedPromptMaxBytes  = 64000
	workflowRunRenderedTitleMaxRunes   = 80
	workflowRunRenderedGateQMaxRunes   = 500
	workflowRunRenderedGateOptMaxRunes = 120
	workflowRunRenderedGateOptMax      = 8
	workflowRunRenderedAgentMaxRunes   = 64
)

// renderedWorkflowRunStep is the validated, variable-expanded form of one template step.
type renderedWorkflowRunStep struct {
	Title        string
	Prompt       string
	AgentRaw     string
	GateQuestion string
	GateOptions  []string
}

// renderWorkflowRunSteps expands placeholders in every step of a template definition
// with the caller's normalized variables and rejects any expanded field that exceeds
// the template authoring bounds or the room-post body cap. Pool directives (for
// example "@all" or "@claude") are left untouched for later resolution against the
// room; any other rendered agent value must stay a single whitespace-free handle.
func renderWorkflowRunSteps(steps []workflowtpl.Step, vars map[string]string) ([]renderedWorkflowRunStep, error) {
	out := make([]renderedWorkflowRunStep, 0, len(steps))
	for i, step := range steps {
		stepNo := i + 1

		title := strings.TrimSpace(workflowtpl.RenderText(step.Title, vars))
		if title == "" {
			title = fmt.Sprintf("步骤 %d", stepNo)
		}
		if utf8.RuneCountInString(title) > workflowRunRenderedTitleMaxRunes {
			return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d title is too long (max %d characters)", stepNo, workflowRunRenderedTitleMaxRunes))
		}

		prompt := strings.TrimSpace(workflowtpl.RenderText(step.Prompt, vars))
		if len(prompt) > workflowRunRenderedPromptMaxBytes {
			return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d prompt is too long (max %d bytes)", stepNo, workflowRunRenderedPromptMaxBytes))
		}

		agentRaw := strings.TrimSpace(workflowtpl.RenderText(step.Agent, vars))
		if agentRaw != "" && poolDirectiveKind(agentRaw) == "" {
			if utf8.RuneCountInString(agentRaw) > workflowRunRenderedAgentMaxRunes {
				return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d agent is too long (max %d characters)", stepNo, workflowRunRenderedAgentMaxRunes))
			}
			if strings.IndexFunc(agentRaw, func(r rune) bool {
				return unicode.IsSpace(r) || unicode.IsControl(r) || r == ','
			}) >= 0 {
				return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d agent must be a single handle without whitespace, commas, or control characters", stepNo))
			}
		}

		gateQ := strings.TrimSpace(workflowtpl.RenderText(step.GateQuestion, vars))
		if utf8.RuneCountInString(gateQ) > workflowRunRenderedGateQMaxRunes {
			return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d gate_question is too long (max %d characters)", stepNo, workflowRunRenderedGateQMaxRunes))
		}

		gateOpts := make([]string, 0, len(step.GateOptions))
		seen := map[string]bool{}
		for _, rawOpt := range step.GateOptions {
			opt := strings.TrimSpace(workflowtpl.RenderText(rawOpt, vars))
			if opt == "" {
				continue
			}
			if utf8.RuneCountInString(opt) > workflowRunRenderedGateOptMaxRunes {
				return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d gate_options entries must be at most %d characters", stepNo, workflowRunRenderedGateOptMaxRunes))
			}
			if seen[opt] {
				continue
			}
			seen[opt] = true
			gateOpts = append(gateOpts, opt)
		}
		if len(gateOpts) > workflowRunRenderedGateOptMax {
			return nil, workflowtpl.ValidationErr(fmt.Sprintf("rendered step %d gate_options accepts at most %d items", stepNo, workflowRunRenderedGateOptMax))
		}

		out = append(out, renderedWorkflowRunStep{
			Title:        title,
			Prompt:       prompt,
			AgentRaw:     agentRaw,
			GateQuestion: gateQ,
			GateOptions:  gateOpts,
		})
	}
	return out, nil
}
