// Command devpod runs a pod for development: twtxter's fixture feeds on one
// port, logging every fetch, and a pod following them on another, with
// three people on it. ada and bob follow overlapping feeds; carol keeps hers
// private, so the fetches show every form of the pod's User-Agent:
//
//	go run ./tools/devpod            (or: make devpod)
//
// The pod serves the embedded web client when `make web` has run; else run
// the client with `npm run dev` in web/, which proxies to the pod. Each run
// starts fresh: the fixtures' times are relative to now.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"git.mills.io/fastidious/twtxter/fixtures"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/server"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/webui"
)

// people are the pod's users and the fixture feeds they follow.
var people = []struct {
	nick    string
	follows []string // fixture ids
	private bool
}{
	{"ada", nil, false}, // all of fixtures.Follows
	{"bob", []string{"prologic", "movq", "lyse", "newsbot", "xuu2"}, false},
	{"carol", []string{"lyse", "stranger"}, true},
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "the pod's address")
	fxAddr := flag.String("fixtures", "127.0.0.1:8081", "the fixture feeds' address")
	interval := flag.Duration("interval", 30*time.Second, "how often the pod fetches each feed")
	live := flag.Duration("live", 2*time.Minute, "how often a fixture feed posts a new twt (0: never)")
	data := flag.String("data", "", "the pod's data folder (default: a fresh temporary one)")
	hook := flag.String("hook", "", "a publish hook, run after each change to a feed")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log, *listen, *fxAddr, *interval, *live, *data, *hook); err != nil {
		log.Error("devpod", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, listen, fxAddr string, interval, live time.Duration, data, hook string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	podURL := "http://" + listen
	if data == "" {
		dir, err := os.MkdirTemp("", "devpod-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		data = dir
	}

	// The fixture feeds, mentioning ada as "me".
	fxLn, err := net.Listen("tcp", fxAddr)
	if err != nil {
		return err
	}
	fx := fixtures.New("http://"+fxAddr, podURL+"/~ada/twtxt.txt", time.Now())
	hits := &hitLog{log: log, hits: map[string]*hit{}}
	go func() { _ = http.Serve(fxLn, hits.wrap(fx.Handler())) }()

	cfg := &config.Config{PublicURL: podURL, Listen: listen, DataDir: data, Name: "devpod"}
	cfg.Fetch.AllowPrivate = []string{"127.0.0.1/32"}
	cfg.Sync.Interval = config.Duration{Duration: interval}
	cfg.Publish.Hook = hook
	if err := cfg.Finish(); err != nil {
		return err
	}
	st, err := store.Open(data)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := seed(ctx, st, fx); err != nil {
		return fmt.Errorf("seeding: %w", err)
	}

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	quiet := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	srv := server.New(cfg, st, quiet, "devpod", webui.Handler())
	if err := srv.Prepare(ctx); err != nil {
		return err
	}
	go srv.Run(ctx)
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	hs.RegisterOnShutdown(srv.Stop)
	go func() { _ = hs.Serve(ln) }()

	if live > 0 {
		go post(ctx, fx, live, log)
	}
	fmt.Fprintf(os.Stderr, "\ndevpod  %s\n", podURL)
	if !webui.Built() {
		fmt.Fprintf(os.Stderr, "        no web client in this build: run `npm run dev` in web/ and open http://127.0.0.1:5173\n")
	}
	fmt.Fprintf(os.Stderr, "        sign in as ada, bob or carol; the password is the nick and \" password\" (\"ada password\")\n")
	fmt.Fprintf(os.Stderr, "        fetches every %s; fixtures at http://%s, fetch counts at http://%s/_hits\n\n", interval, fxAddr, fxAddr)
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}

// seed puts the people on the pod and has them follow their feeds.
func seed(ctx context.Context, st *store.Store, fx *fixtures.Server) error {
	_, tokenHash := auth.NewToken()
	if err := st.SetKV(ctx, store.SetupTokenKey, tokenHash); err != nil {
		return err
	}
	var admin store.User
	now := time.Now()
	for i, p := range people {
		pw, err := auth.HashPassword(p.nick + " password")
		if err != nil {
			return err
		}
		var u store.User
		if i == 0 {
			u, err = st.Setup(ctx, tokenHash, p.nick, pw)
			admin = u
		} else {
			_, codeHash := auth.NewInviteCode()
			if _, err = st.CreateInvite(ctx, codeHash, admin, now.Add(time.Hour)); err == nil {
				u, err = st.Join(ctx, codeHash, p.nick, pw)
			}
		}
		if err != nil {
			return err
		}
		if p.private {
			if err := st.SetFollowsPublic(ctx, u.ID, false); err != nil {
				return err
			}
		}
		follows := p.follows
		nicks := map[string]string{}
		if follows == nil {
			for _, f := range fixtures.Follows {
				follows = append(follows, f[1])
				nicks[f[1]] = f[0]
			}
		}
		for _, id := range follows {
			url := fx.URL(id)
			f, err := st.EnsureFeed(ctx, url, twtxt.NormalizeFeedURL(url), now)
			if err != nil {
				return err
			}
			if err := st.Subscribe(ctx, u.ID, f.ID, nicks[id], now); err != nil {
				return err
			}
		}
	}
	return nil
}

// post has a fixture feed post now and then, for the "new twts" pill.
func post(ctx context.Context, fx *fixtures.Server, every time.Duration, log *slog.Logger) {
	who := []string{"movq", "prologic", "lyse"}
	t := time.NewTicker(every)
	defer t.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			id := who[n%len(who)]
			fx.AddTwt(id, now, fmt.Sprintf("Live from devpod, twt number %d.", n))
			log.Info("fixture posted", "feed", id, "n", n)
		}
	}
}

type hit struct {
	Count     int    `json:"count"`
	UserAgent string `json:"userAgent"`
}

// hitLog counts and logs the fixture server's requests, and serves the
// counts at /_hits.
type hitLog struct {
	log  *slog.Logger
	mu   sync.Mutex
	hits map[string]*hit
}

func (h *hitLog) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_hits" {
			h.mu.Lock()
			b, _ := json.MarshalIndent(h.hits, "", "  ")
			h.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
			return
		}
		h.mu.Lock()
		e := h.hits[r.URL.Path]
		if e == nil {
			e = &hit{}
			h.hits[r.URL.Path] = e
		}
		e.Count++
		e.UserAgent = r.UserAgent()
		n := e.Count
		h.mu.Unlock()
		h.log.Info("fixture fetch", "path", r.URL.Path, "n", n, "ua", r.UserAgent())
		next.ServeHTTP(w, r)
	})
}
