package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/master2sid2/homedash/internal/module"
)

type limitWriter struct {
	bytes.Buffer
	max int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if room := w.max - w.Len(); room < len(p) {
		w.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return w.Buffer.Write(p)
}

// runPlugin starts the program of a source plugin. Arguments arrive as JSON on
// stdin (never through a shell); stdout must be JSON or text. Programs come
// only from the plugins directory on disk, never from the web UI.
func (c *Client) runPlugin(ctx context.Context, r Request) (any, error) {
	p, ok := c.reg.Plugin(r.Plugin)
	if !ok || p.Kind != module.KindSource {
		return nil, fmt.Errorf("source plugin %q is not installed", r.Plugin)
	}
	ctx, cancel := context.WithTimeout(ctx, module.Duration(p.Timeout, 30*time.Second))
	defer cancel()
	args := module.WithDefaults(p.Options, r.Args)
	in, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	name := p.Command[0]
	if strings.HasPrefix(name, "./") {
		name = filepath.Join(p.Dir, name)
	}
	cmd := exec.CommandContext(ctx, name, p.Command[1:]...) //nolint:gosec // installed by the operator
	cmd.Dir, cmd.WaitDelay = p.Dir, 2*time.Second
	cmd.Stdin = bytes.NewReader(in)
	for _, k := range []string{"PATH", "HOME", "LANG", "TZ", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	out, errOut := &limitWriter{max: maxResponse}, &limitWriter{max: 4096}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("plugin %s: no answer in time", p.ID)
		}
		return nil, fmt.Errorf("plugin %s: %w%s", p.ID, err, snippet(errOut.Bytes()))
	}
	return parseBody(out.Bytes(), r.Format, "")
}
