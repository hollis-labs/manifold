package plan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUISyncPageRequirements(t *testing.T) {
	needUnix(t)
	for _, tc := range []struct {
		name, metadata, fail, status string
		add                          bool
	}{
		{"metadata", `{"surface":{"registryItems":"dist/registry-items.json"}}`, "", StepOK, true},
		{"no page", "", "", StepOK, false},
		{"legacy page", `{}`, "", StepOK, false},
		{"invalid metadata", `{"surface":`, "", StepFailed, false},
		{"required items fail", `{"surface":{"registryItems":"dist/registry-items.json"}}`, "add", StepFailed, true},
		{"sync fails first", `{"surface":{"registryItems":"dist/registry-items.json"}}`, "sync", StepFailed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, bin := t.TempDir(), t.TempDir()
			// The registry may live below the repository root.
			web := filepath.Join(src, "web")
			page := filepath.Join(web, "node_modules", "@hollis-labs", "surface-page")
			for _, dir := range []string{page, filepath.Join(web, "node_modules", ".bin")} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.metadata != "" {
				if err := os.WriteFile(filepath.Join(page, "package.json"), []byte(tc.metadata), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(web, "node_modules", ".bin", "surface-ui"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(src, "commands.log")
			body := `#!/bin/sh
if [ "$3" = "--help" ]; then echo 'sync add'; exit 0; fi
echo "$PWD: $*" >> "$COMMAND_LOG"
if [ "$3" = "$FAIL_COMMAND" ]; then echo 'registry failed'; exit 3; fi
`
			if err := os.WriteFile(filepath.Join(bin, "npx"), []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			m := newManager(t, Config{Dir: t.TempDir(), Resolve: resolveRepo("acme/desk"),
				Execute: func(ctx context.Context, r *Run) error {
					s := sandbox{r: r, src: src, timeout: 10 * time.Second,
						env: []string{"PATH=" + bin, "COMMAND_LOG=" + log, "FAIL_COMMAND=" + tc.fail}}
					return s.uiSync(ctx, "web/ui.lock.json", true, "v0.28.8")
				}})
			q, err := m.Submit("desk", []Change{{Kind: KindSetLine}})
			if err != nil {
				t.Fatal(err)
			}
			p := wait(t, m, q.ID)
			wantStatus := StatusReady
			if tc.status == StepFailed {
				wantStatus = StatusFailed
			}
			if p.Status != wantStatus {
				t.Errorf("plan status = %s: %s", p.Status, p.Error)
			}
			for _, step := range p.Steps {
				if step.Name == stepUISync && step.Status != tc.status {
					t.Errorf("sync step: %+v", step)
				}
			}
			commands, err := os.ReadFile(log)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			add := web + ": --no-install surface-ui add --for @hollis-labs/surface-page\n"
			if got := strings.Contains(string(commands), add); got != tc.add {
				t.Errorf("add ran = %v; commands:\n%s", got, commands)
			}
			if tc.add && !strings.HasPrefix(string(commands), web+": --no-install surface-ui sync\n") {
				t.Errorf("sync must precede add: %s", commands)
			}
		})
	}
}
