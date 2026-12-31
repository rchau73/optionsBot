package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The cloud CD workflow (docs/cloud.md): what keeps it from deploying what it
// should not. A person approves production in the GitHub Environment; these
// pin the rest.

type cdWorkflow struct {
	Jobs map[string]struct {
		If          string            `yaml:"if"`
		Needs       any               `yaml:"needs"`
		Environment map[string]string `yaml:"environment"`
		Env         map[string]string `yaml:"env"`
		Steps       []struct {
			If  string            `yaml:"if"`
			Run string            `yaml:"run"`
			Env map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readCDWorkflow(t *testing.T) (cdWorkflow, string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "cd.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var w cdWorkflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatalf("cd.yml does not parse: %v", err)
	}
	return w, string(b)
}

// Off until CD_ENABLED: the plan job is the only root, and every other job needs it.
func TestCDWorkflow_OffUntilEnabled(t *testing.T) {
	w, _ := readCDWorkflow(t)
	if !strings.Contains(w.Jobs["plan"].If, "vars.CD_ENABLED == 'true'") {
		t.Fatalf("plan must run only with vars.CD_ENABLED == 'true', if: %q", w.Jobs["plan"].If)
	}
	for id, job := range w.Jobs {
		if id == "plan" {
			continue
		}
		needs := []string{}
		switch n := job.Needs.(type) {
		case string:
			needs = append(needs, n)
		case []any:
			for _, x := range n {
				needs = append(needs, x.(string))
			}
		}
		found := false
		for _, n := range needs {
			found = found || n == "plan"
		}
		if !found {
			t.Errorf("job %s does not need plan: it would run with CD off", id)
		}
	}
}

// The deploy runs in the GitHub Environment the plan picked (approval,
// branch rules, its own variables and secrets), and production only after the gate.
func TestCDWorkflow_DeployBehindEnvironmentAndGate(t *testing.T) {
	w, _ := readCDWorkflow(t)
	d := w.Jobs["deploy"]
	if d.Environment["name"] != "${{ needs.plan.outputs.environment }}" {
		t.Errorf("deploy environment = %q, want the plan's", d.Environment["name"])
	}
	for _, want := range []string{"needs.gate.result == 'success'", "needs.plan.outputs.environment == 'staging' && needs.gate.result == 'skipped'"} {
		if !strings.Contains(d.If, want) {
			t.Errorf("deploy if: %q lacks %q", d.If, want)
		}
	}
	if !strings.Contains(w.Jobs["gate"].If, "needs.plan.outputs.environment == 'production'") {
		t.Errorf("the soak gate must run for production, if: %q", w.Jobs["gate"].If)
	}
}

// No ${{ }} inside a run script: inputs and refs reach scripts through env
// (a crafted tag name or escalation reason cannot inject shell).
func TestCDWorkflow_NoExpressionsInScripts(t *testing.T) {
	w, _ := readCDWorkflow(t)
	for id, job := range w.Jobs {
		for i, s := range job.Steps {
			if strings.Contains(s.Run, "${{") {
				t.Errorf("job %s step %d: ${{ }} in run; pass it through env", id, i)
			}
		}
	}
}

// The deployed commit is the run's own (GitHub records the deployment under
// it, and soak_gate.py reads those records): no input names a commit.
func TestCDWorkflow_DeploysTheRunsOwnCommit(t *testing.T) {
	_, raw := readCDWorkflow(t)
	if !strings.Contains(raw, `commit="$GITHUB_SHA"`) {
		t.Error("plan must deploy $GITHUB_SHA")
	}
	if regexp.MustCompile(`(?m)^\s+(ref|commit|sha):\s*$`).MatchString(strings.Split(raw, "jobs:")[0]) {
		t.Error("a workflow_dispatch input names a commit: the deployment record would not match it")
	}
}

// docker-compose.cloud.yml covers every service of docker-compose.yml with an
// image and no build: one left out would build on the host.
func TestCDCompose_CloudOverlayCoversEveryService(t *testing.T) {
	services := func(name string) map[string]yaml.Node {
		b, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Services map[string]yaml.Node `yaml:"services"`
		}
		if err := yaml.Unmarshal(b, &f); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return f.Services
	}
	base, cloud := services("docker-compose.yml"), services("docker-compose.cloud.yml")
	var names []string
	for n := range base {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		node, ok := cloud[n]
		if !ok {
			t.Errorf("docker-compose.cloud.yml has no %s", n)
			continue
		}
		keys := map[string]string{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			keys[node.Content[i].Value] = node.Content[i+1].Tag
		}
		if keys["build"] != "!reset" {
			t.Errorf("%s: build must be !reset null in the cloud overlay", n)
		}
		if _, ok := keys["image"]; !ok {
			t.Errorf("%s: no image in the cloud overlay", n)
		}
	}
	for n := range cloud {
		if _, ok := base[n]; !ok {
			t.Errorf("docker-compose.cloud.yml has %s, which docker-compose.yml does not", n)
		}
	}
}
