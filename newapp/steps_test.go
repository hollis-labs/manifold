package newapp

import (
	"context"
	"reflect"
	"testing"
)

func TestStructuredStepsKeepCommandBoundaries(t *testing.T) {
	e, _ := engine(t)
	title := "A title; $(do-not-execute) = literal"
	p, err := e.Preview(context.Background(), Request{Preset: "manifold-desk", Inputs: map[string]any{"repo_name": "sample", "title": title, "shared_modules": "notes"}})
	if err != nil {
		t.Fatal(err)
	}
	var render, init, check *Step
	for i := range p.Steps {
		step := &p.Steps[i]
		if len(step.Argv) >= 2 && step.Argv[0] == "go" && step.Argv[1] == "run" {
			render = step
		}
		if reflect.DeepEqual(step.Argv, []string{"git", "init"}) {
			init = step
		}
		if reflect.DeepEqual(step.Argv, []string{"make", "check"}) {
			check = step
		}
		if step.Effects.StartsService {
			t.Fatal("creation steps must not start a service")
		}
		if step.Effects.CreatesCommit && (!step.Manual || len(step.Argv) != 0) {
			t.Fatal("commit requires manual reviewed paths")
		}
	}
	if render == nil || render.Cwd != "." || render.Env["GOWORK"] != "off" || !render.Effects.MayAccessNetwork || !render.Effects.WritesWorkspaceFiles {
		t.Fatalf("render: %+v", render)
	}
	found := false
	for i, arg := range render.Argv {
		if arg == "title="+title {
			found = i > 0 && render.Argv[i-1] == "--input"
		}
	}
	if !found {
		t.Fatalf("title lost its single-argument boundary: %q", render.Argv)
	}
	if init == nil || init.Cwd != "sample" || init.Effects.MayAccessNetwork {
		t.Fatalf("init: %+v", init)
	}
	if check == nil || check.Cwd != "sample" || len(check.Prerequisites) == 0 {
		t.Fatalf("check: %+v", check)
	}
}

func TestStructuredLegacyManualManifest(t *testing.T) {
	p := &Preview{Inputs: map[string]any{"repo_name": "sample"}, Files: []File{}}
	shape(p, Preset{ID: "legacy-custom", Desk: true})
	found := false
	for _, step := range p.Steps {
		if step.Manual && !step.Effects.CreatesCommit {
			found = true
			if len(step.Argv) != 0 || step.Cwd != "sample" || !step.Effects.WritesWorkspaceFiles {
				t.Fatalf("manual action: %+v", step)
			}
		}
	}
	if !found {
		t.Fatal("missing manual manifest action")
	}
}
