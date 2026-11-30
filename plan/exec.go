package plan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TailBytes is how much of a step's output is kept.
const TailBytes = 4 << 10

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu   sync.Mutex
	max  int
	buf  []byte
	lost bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
		t.lost = true
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// tail is the last n bytes of s, starting on a line where it can, marked when cut.
func tail(s string, n int, cut bool) string {
	if len(s) > n {
		s = s[len(s)-n:]
		if i := strings.IndexByte(s, '\n'); i >= 0 && i < 200 {
			s = s[i+1:]
		}
		cut = true
	}
	if cut {
		s = "[... earlier output not kept]\n" + s
	}
	return s
}

// cmdResult is one command's outcome. Output is scrubbed and cut to TailBytes.
type cmdResult struct {
	Output string
	Took   time.Duration
	Err    error
}

// runCmd runs argv in dir with exactly env, for at most timeout. Its whole process group is
// killed when the time is up. The output kept is scrubbed of every secret before it is cut,
// so a secret on the cut cannot leave half of itself behind.
func runCmd(ctx context.Context, dir string, env []string, timeout time.Duration, sec secrets, argv ...string) cmdResult {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 64 KB before scrubbing, 4 KB after.
	out := &tailBuffer{max: 64 << 10}
	bin, err := lookPath(argv[0], env)
	if err != nil {
		return cmdResult{Output: err.Error(), Err: err}
	}
	cmd := exec.CommandContext(ctx, bin, argv[1:]...) //nolint:gosec // the plan's own fixed commands
	cmd.Args[0] = argv[0]
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Stdin = bytes.NewReader(nil)
	setProcessGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	start := time.Now()
	err = cmd.Run()
	took := time.Since(start)
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("timed out after %s", timeout)
	} else if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			err = fmt.Errorf("exit status %d", ee.ExitCode())
		}
	}
	if err != nil {
		err = errors.New(sec.scrub(err.Error()))
	}
	return cmdResult{Output: tail(sec.scrub(out.String()), TailBytes, out.lost), Took: took, Err: err}
}

// lookPath finds name on the PATH in env (exec.Command would search the server's own).
func lookPath(name string, env []string) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}
	pathList := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathList = v
		}
	}
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: not found on the tools' PATH", name)
}
