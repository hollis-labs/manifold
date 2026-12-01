package plan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebBuildCheck(t *testing.T) {
	needUnix(t)
	for _, tc := range []struct {
		name, pkg, fail, status, detail, gate string
		runBuild                              bool
	}{
		{"build", `{"scripts":{"build":"vite build"}}`, "", StepOK, "npm run build (", "", true},
		{"bundle failure", `{"scripts":{"ui:verify":"surface-ui verify","typecheck":"tsc --noEmit","build":"vite build"}}`, "run build", StepFailed, "exit status 3", "the check web build failed", true},
		{"no build", `{"scripts":{"typecheck":"tsc --noEmit"}}`, "", StepSkipped, "package.json has no build script", "", false},
		{"no package", "", "", StepSkipped, "no package.json at the repository root", "", false},
		{"install failure", `{"scripts":{"build":"vite build"}}`, "ci --ignore-scripts --no-audit --no-fund", StepSkipped, "npm ci failed", "the check ui:verify failed", false},
		{"verify failure still builds", `{"scripts":{"ui:verify":"surface-ui verify","build":"vite build"}}`, "run ui:verify", StepOK, "npm run build (", "the check ui:verify failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, bin := t.TempDir(), t.TempDir()
			if tc.pkg != "" {
				if err := os.WriteFile(filepath.Join(src, "package.json"), []byte(tc.pkg), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(src, "commands.log")
			for _, name := range []string{"go", "npm", "npx"} {
				body := `#!/bin/sh
echo "$*" >> "$COMMAND_LOG"
if [ "$*" = "$FAIL_COMMAND" ]; then
  echo 'bundle diagnostic: ` + readTok + `'
  exit 3
fi
`
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			m := newManager(t, Config{
				Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"), ApplyRepos: []string{"acme/desk"},
				WriteTokenDir: tokenDir(t, "acme", writeTok),
				Execute: func(ctx context.Context, r *Run) error {
					r.sec.add(readTok)
					s := sandbox{r: r, src: src, goDir: ".", timeout: 10 * time.Second,
						env: []string{"PATH=" + bin, "COMMAND_LOG=" + log, "FAIL_COMMAND=" + tc.fail}}
					s.checks(ctx)
					r.Update(func(p *Plan) { p.Files = []FileStat{{Path: "app.go", Added: 1}} })
					return os.WriteFile(r.DiffPath(), []byte("test diff"), 0o600)
				},
			})
			p := submitReady(t, m)
			if len(p.Checks) != 6 {
				t.Fatalf("checks: %+v", p.Checks)
			}
			c := p.Checks[5]
			if tc.fail == "run build" {
				for _, prior := range p.Checks[:5] {
					if prior.Status != StepOK {
						t.Errorf("check before bundle failure: %+v", prior)
					}
				}
			}
			if c.Name != "web build" || c.Status != tc.status || !strings.Contains(c.Detail, tc.detail) {
				t.Errorf("web build: %+v", c)
			}
			if c.Status == StepFailed && (!strings.Contains(c.Detail, "bundle diagnostic: [redacted]") || strings.Contains(c.Detail, readTok)) {
				t.Errorf("build failure diagnostic: %s", c.Detail)
			}
			if p.Apply.Reason != tc.gate || p.Apply.Allowed != (tc.gate == "") {
				t.Errorf("apply gate: %+v", p.Apply)
			}
			commands, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(commands), "run build\n"); got != tc.runBuild {
				t.Errorf("build ran = %v; commands:\n%s", got, commands)
			}
		})
	}
}
