package scaffolding_test

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Exercise the existing identity and offline-backup mechanisms without a provider,
// service, real user configuration or external content directory.
func driveManifoldApp(t *testing.T, bin string, notes bool) {
	t.Helper()
	data, state := t.TempDir(), t.TempDir()
	cfg := filepath.Join(state, "config.yaml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(data string) []string {
		// Deliberately omit inherited provider credentials and home configuration.
		return []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + state, "HOME=" + state,
			"READY_DESK_DATA_DIR=" + data, "SUBSTRATE_CONFIG=" + cfg,
			"XDG_CONFIG_HOME=" + state, "XDG_STATE_HOME=" + state,
			"XDG_DATA_HOME=" + state, "XDG_CACHE_HOME=" + state}
	}
	cli := func(input string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir, cmd.Env, cmd.Stdin = state, env(data), strings.NewReader(input)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("app CLI %v: %v\n%s", args, err, out)
		}
	}
	var secret [24]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	password := hex.EncodeToString(secret[:])
	cli(password+"\n", "identity", "setup", "--username", "owner", "--display-name", "Owner")
	keys := map[string]string{}
	for _, scope := range []string{"read", "use"} {
		path := filepath.Join(state, scope+".key")
		cli("", "identity", "key", "create", "--name", scope, "--scope", "ready-desk."+scope, "--out", path)
		keys[scope] = strings.TrimSpace(readFile(t, path))
	}
	start := func(data string) (string, func()) {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		_ = l.Close()
		log, err := os.CreateTemp(state, "server-*.log")
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "serve")
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = state, append(env(data), "READY_DESK_ADDR="+addr), log, log
		if err := cmd.Start(); err != nil {
			_ = log.Close()
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		stopped := false
		stop := func() {
			t.Helper()
			if stopped {
				return
			}
			stopped = true
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("app exit: %v", err)
				}
			case <-time.After(20 * time.Second):
				_ = cmd.Process.Kill()
				<-done
				t.Error("app did not stop")
			}
			_ = log.Close()
		}
		t.Cleanup(stop)
		client := &http.Client{Timeout: time.Second}
		for i := 0; i < 100; i++ {
			if r, err := client.Get("http://" + addr + "/healthz"); err == nil {
				_ = r.Body.Close()
				if r.StatusCode == http.StatusOK {
					return "http://" + addr, stop
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		stop()
		t.Fatalf("app did not start:\n%s", readFile(t, log.Name()))
		return "", stop
	}
	client := &http.Client{Timeout: 10 * time.Second}
	request := func(c *http.Client, base, method, path, body, key string) (int, string, http.Header) {
		t.Helper()
		r, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Origin", base)
		r.Header.Set("X-Requested-With", "acceptance")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(b), resp.Header
	}
	check := func(base string, restored bool) {
		t.Helper()
		// Public release metadata and health/sign-in entry points are intentional;
		// app data and MCP remain authenticated and scoped, including on loopback.
		for _, method := range []string{"GET", "HEAD"} {
			if code, body, _ := request(client, base, method, "/api/version", "", ""); code != 200 {
				t.Fatalf("public version %s: %d %s", method, code, body)
			}
		}
		if code, body, _ := request(client, base, "GET", "/healthz", "", ""); code != 200 {
			t.Fatalf("public health: %d %s", code, body)
		}
		if code, body, _ := request(client, base, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, ""); code != 401 {
			t.Fatalf("anonymous MCP: %d %s", code, body)
		}
		if code, body, _ := request(client, base, "GET", "/api/desk", "", ""); code != 401 {
			t.Fatalf("anonymous desk: %d %s", code, body)
		}
		if code, body, _ := request(client, base, "GET", "/api/desk", "", keys["read"]); code != 200 {
			t.Fatalf("read-scoped desk: %d %s", code, body)
		}
		if code, body, _ := request(client, base, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, keys["read"]); code != 403 {
			t.Fatalf("read key must not invoke MCP POST: %d %s", code, body)
		}
		for _, tool := range []string{"start_greet", "extra_greet"} {
			code, body, _ := request(client, base, "POST", "/api/tools/"+tool, `{"name":"App owner"}`, keys["use"])
			if code != 200 || !strings.Contains(body, "Hello, App owner.") {
				t.Fatalf("app-owned tool %s: %d %s", tool, code, body)
			}
		}
		// Exercise the MCP transport as well as REST, without asking an agent/provider.
		code, body, _ := request(client, base, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"extra_greet","arguments":{"name":"MCP"}}}`, keys["use"])
		if code != 200 || !strings.Contains(body, "Hello, MCP.") {
			t.Fatalf("use-scoped MCP: %d %s", code, body)
		}
		jar, _ := cookiejar.New(nil)
		owner := &http.Client{Jar: jar, Timeout: 10 * time.Second}
		login, _ := json.Marshal(map[string]string{"username": "owner", "password": password})
		if code, body, _ := request(owner, base, "POST", "/api/login", string(login), ""); code != 200 {
			t.Fatalf("owner login (restored=%v): %d %s", restored, code, body)
		}
		if code, body, _ := request(owner, base, "GET", "/api/desk", "", ""); code != 200 {
			t.Fatalf("owner desk: %d %s", code, body)
		}
		if notes {
			if !restored {
				code, body, _ := request(owner, base, "POST", "/api/tools/notes_write", `{"path":"acceptance.md","text":"Local backup proof"}`, "")
				if code != 200 || !strings.Contains(body, "acceptance.md") {
					t.Fatalf("notes write: %d %s", code, body)
				}
			}
			code, body, _ := request(client, base, "POST", "/api/tools/notes_read", `{"path":"acceptance.md"}`, keys["use"])
			if code != 200 || !strings.Contains(body, "Local backup proof") {
				t.Fatalf("notes read (restored=%v): %d %s", restored, code, body)
			}
		}
	}
	base, stop := start(data)
	check(base, false)
	stop()
	// An offline, permission-preserving archive of the whole app directory is
	// restored to another directory. Login, keys and selected-module content must survive.
	archive, restored := filepath.Join(state, "backup.tar"), t.TempDir()
	for _, args := range [][]string{{"-cpf", archive, "-C", data, "."}, {"-xpf", archive, "-C", restored}} {
		cmd := exec.Command("tar", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("offline archive/restore: %v\n%s", err, out)
		}
	}
	if err := os.Chmod(archive, 0o600); err != nil {
		t.Fatal(err)
	}
	base, stop = start(restored)
	check(base, true)
	stop()
}
