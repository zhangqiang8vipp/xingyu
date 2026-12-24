package workflowtpl

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNormalizeStepDependenciesAndGates(t *testing.T) {
	// Default linear deps stay nil (omitted), empty array means explicit parallel.
	raw := json.RawMessage(`{"steps":[
		{"title":"a","prompt":"p a"},
		{"title":"b","prompt":"p b"},
		{"title":"c","prompt":"p c","depends_on":[]},
		{"title":"d","prompt":"p d","depends_on":[2,0,2]}
	]}`)
	def, out, err := NormalizeDefinition(raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(def.Steps) != 4 {
		t.Fatalf("steps = %d", len(def.Steps))
	}
	if def.Steps[0].DependsOn != nil || def.Steps[1].DependsOn != nil {
		t.Fatalf("default deps should be nil: %+v %+v", def.Steps[0].DependsOn, def.Steps[1].DependsOn)
	}
	if def.Steps[2].DependsOn == nil || len(*def.Steps[2].DependsOn) != 0 {
		t.Fatalf("explicit parallel deps = %+v", def.Steps[2].DependsOn)
	}
	if def.Steps[3].DependsOn == nil || len(*def.Steps[3].DependsOn) != 2 || (*def.Steps[3].DependsOn)[0] != 0 || (*def.Steps[3].DependsOn)[1] != 2 {
		t.Fatalf("deduped sorted deps = %+v", def.Steps[3].DependsOn)
	}
	// Normalized JSON keeps explicit [] but omits default nil.
	if !strings.Contains(string(out), `"depends_on":[]`) {
		t.Fatalf("normalized json should keep explicit empty deps: %s", out)
	}
	if strings.Count(string(out), `"depends_on"`) != 2 {
		t.Fatalf("expected 2 depends_on fields in normalized json: %s", out)
	}

	// Validation failures.
	bad := []struct {
		raw  string
		want string
	}{
		{`{"steps":[{"title":"a","prompt":"p","depends_on":[0]}]}`, "must reference an earlier step"},
		{`{"steps":[{"title":"a","prompt":"p"},{"title":"b","prompt":"p","depends_on":[1]}]}`, "must reference an earlier step"},
		{`{"steps":[{"title":"a","prompt":"p","depends_on":[-1]}]}`, "must reference an earlier step"},
		{`{"steps":[{"title":"a","prompt":"p","gate_options":["yes"]}]}`, "gate_question is required"},
		{`{"steps":[{"title":"a","prompt":"p","gate_question":"ok?","gate_options":["a","b","c","d","e","f","g","h","i"]}]}`, "at most 8 items"},
		{`{"steps":[{"title":"a","prompt":"p","gate_question":"ok?","gate_options":[""]}]}`, "1..120 characters"},
		{`{"steps":[{"title":"a","prompt":"p","gate_question":"ok?","gate_options":["` + strings.Repeat("x", 121) + `"]}]}`, "1..120 characters"},
		{`{"steps":[{"title":"a","prompt":"p","gate_question":"` + strings.Repeat("x", 501) + `"}]}`, "gate_question is too long"},
	}
	for _, c := range bad {
		if _, _, err := NormalizeDefinition(json.RawMessage(c.raw)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("raw=%s want error containing %q, got %v", c.raw, c.want, err)
		}
	}

	// Gate options dedupe and render through variables, preserving deps.
	def2, _, err := NormalizeDefinition(json.RawMessage(`{"steps":[
		{"title":"review {{repo}}","prompt":"p1"},
		{"title":"decide","prompt":"p2","depends_on":[0],"gate_question":"Ship {{repo}}?","gate_options":["Ship","Hold","Ship"]}
	]}`))
	if err != nil {
		t.Fatalf("normalize gate: %v", err)
	}
	if len(def2.Steps[1].GateOptions) != 2 {
		t.Fatalf("gate options dedupe = %+v", def2.Steps[1].GateOptions)
	}
	rendered := RenderDefinition(def2, map[string]string{"repo": "xingyu"})
	if rendered.Steps[1].GateQuestion != "Ship xingyu?" {
		t.Fatalf("rendered gate question = %q", rendered.Steps[1].GateQuestion)
	}
	if len(rendered.Steps[1].GateOptions) != 2 || rendered.Steps[1].GateOptions[0] != "Ship" {
		t.Fatalf("rendered gate options = %+v", rendered.Steps[1].GateOptions)
	}
	if rendered.Steps[1].DependsOn == nil || len(*rendered.Steps[1].DependsOn) != 1 || (*rendered.Steps[1].DependsOn)[0] != 0 {
		t.Fatalf("rendered deps = %+v", rendered.Steps[1].DependsOn)
	}
	// Variables used only inside gate text are inferred as required.
	missing := MissingVariables(def2, map[string]string{})
	if len(missing) != 1 || missing[0] != "repo" {
		t.Fatalf("missing vars = %+v", missing)
	}
}