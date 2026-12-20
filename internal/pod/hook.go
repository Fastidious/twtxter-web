package pod

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Hook is the admin's publish hook: a shell command the pod runs after a
// person's feed changes, to mirror it elsewhere. People on the pod never
// run commands of their own.
type Hook struct {
	Command string
	Timeout time.Duration     // default 60s
	Env     map[string]string // added to the curated environment
}

// hookOutputMax caps what's kept of a run's output.
const hookOutputMax = 16 << 10

// hooks runs the hook: one run at a time per person, a change that comes
// in meanwhile folded into one more run after it, and at most two runs
// across the pod.
type hooks struct {
	cfg  Hook
	st   *store.Store
	log  *slog.Logger
	sem  chan struct{}
	mu   sync.Mutex
	busy map[int64]*hookState
	wg   sync.WaitGroup
}

type hookState struct {
	next *Change // a change waiting for the run in progress
	user store.User
	feed string
}

func newHooks(cfg Hook, st *store.Store, log *slog.Logger) *hooks {
	if cfg.Timeout <= 0 {
		cfg.Timeout = time.Minute
	}
	return &hooks{cfg: cfg, st: st, log: log, sem: make(chan struct{}, 2), busy: map[int64]*hookState{}}
}

// run starts the hook for a change to u's feed, or folds the change into
// the run after the one in progress.
func (h *hooks) run(u store.User, feedFile string, ch Change) {
	if strings.TrimSpace(h.cfg.Command) == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if st, ok := h.busy[u.ID]; ok {
		if st.next == nil {
			st.next = &ch
		} else {
			st.next = merge(*st.next, ch)
		}
		return
	}
	h.busy[u.ID] = &hookState{user: u, feed: feedFile}
	h.wg.Add(1)
	go h.loop(u.ID, ch)
}

// merge folds two changes: the latest action, every file.
func merge(a, b Change) *Change {
	out := b
	for _, f := range a.Files {
		if !slices.Contains(out.Files, f) {
			out.Files = append(out.Files, f)
		}
	}
	return &out
}

func (h *hooks) loop(userID int64, ch Change) {
	defer h.wg.Done()
	for {
		h.mu.Lock()
		st := h.busy[userID]
		h.mu.Unlock()
		h.sem <- struct{}{}
		h.once(st.user, st.feed, ch)
		<-h.sem
		h.mu.Lock()
		if st.next == nil {
			delete(h.busy, userID)
			h.mu.Unlock()
			return
		}
		ch, st.next = *st.next, nil
		h.mu.Unlock()
	}
}

// once runs the hook in the feed's folder with a curated environment: the
// pod's own variables don't leak into it. A removed feed's folder is gone,
// so its hook runs in the folder of everyone's feeds.
func (h *hooks) once(u store.User, feedFile string, ch Change) {
	ctx, cancel := context.WithTimeout(context.Background(), h.cfg.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", h.cfg.Command)
	isolate(cmd)
	cmd.Dir = filepath.Dir(feedFile)
	if ch.Action == "remove" {
		cmd.Dir = filepath.Dir(cmd.Dir)
	}
	cmd.Env = h.env(u, feedFile, ch)
	cmd.Stdin = nil
	var out capped
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 2 * time.Second
	start := time.Now()
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("timed out after %s", h.cfg.Timeout)
	}
	run := store.HookRun{UserID: u.ID, Nick: u.Nick, Action: ch.Action, Started: start, Duration: time.Since(start), OK: err == nil, Output: strings.TrimSpace(out.String())}
	if err != nil {
		run.Output = strings.TrimSpace(run.Output + "\n" + err.Error())
		h.log.Warn("publish hook failed", "user", u.Nick, "action", ch.Action, "err", err)
	}
	if err := h.st.AddHookRun(context.Background(), run); err != nil {
		h.log.Error("recording a hook run", "err", err)
	}
}

func (h *hooks) env(u store.User, feedFile string, ch Change) []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "LANG", "LC_ALL", "TZ", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	keys := make([]string, 0, len(h.cfg.Env))
	for k := range h.cfg.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+h.cfg.Env[k])
	}
	// An archive goes before the feed that points at it, so a mirror that
	// copies the files in this order never serves a "# prev" to nothing.
	var files []string
	rest := []string{feedFile}
	for _, f := range ch.Files {
		if filepath.Ext(f) == ".txt" {
			files = append(files, f)
		} else {
			rest = append(rest, f)
		}
	}
	files = append(files, rest...)
	return append(env,
		"TWTXTER_USER="+u.Nick,
		"TWTXTER_FEED_FILE="+feedFile,
		"TWTXTER_FEED_DIR="+filepath.Dir(feedFile),
		"TWTXTER_CHANGED_FILES="+strings.Join(files, "\n"),
		"TWTXTER_ACTION="+ch.Action,
		"TWTXTER_TWT_HASH="+ch.Hash,
		"GIT_TERMINAL_PROMPT=0", // never wait for credentials nobody can type
	)
}

// wait blocks until no hook runs.
func (h *hooks) wait() { h.wg.Wait() }

// capped keeps the first hookOutputMax bytes written to it.
type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
	cut bool
}

func (c *capped) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := hookOutputMax - c.buf.Len(); room > 0 {
		c.buf.Write(b[:min(len(b), room)])
	}
	if c.buf.Len() >= hookOutputMax {
		c.cut = true
	}
	return len(b), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cut {
		return c.buf.String() + "\n[output cut at 16 KB]"
	}
	return c.buf.String()
}
