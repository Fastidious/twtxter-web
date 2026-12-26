// Command twtxterd is a self-hosted twtxt pod: a web client for several
// people, which also hosts their feeds.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"
	_ "time/tzdata" // searches' dates are days in the reader's time zone, whatever zones the server has

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/auth"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/server"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/webui"
)

// version is set at release time with -ldflags "-X main.version=…".
var version = ""

const devVersion = "0.3.11"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "serve":
		err = serve(args)
	case "admin":
		err = admin(args)
	case "migrate":
		err = migrate(args)
	case "backup":
		err = backup(args)
	case "version", "--version", "-v":
		fmt.Println("twtxterd", appVersion())
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "twtxterd: unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "twtxterd:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: twtxterd <command> [flags]

Commands:
  serve                 run the pod
  admin invite          print an invite link (-by nick: whose invite it is)
  admin passwd <nick>   give an account a new random password, signing it out
  admin promote <nick>  make an account an admin
  admin demote <nick>   make an admin an ordinary account
  admin quota <nick> <n>  let an account invite n more people
  admin users           list the accounts
  admin domains         list the custom domains, the pod's too
  admin verify <host>   verify a custom domain without its DNS record
  migrate               bring the database to this version's schema
  backup <file>         write a copy of the database, while the pod runs
  version               print the version

Every command takes -config <file.toml>, and -data, -listen and
-public-url to override the file. Run "twtxterd serve -h" for more.
`)
}

// flags are the configuration flags every command takes.
type flags struct {
	config, data, listen, public *string
}

func configFlags(fs *flag.FlagSet) flags {
	return flags{
		config: fs.String("config", "", "TOML configuration `file`"),
		data:   fs.String("data", "", "data `directory` (default \"data\")"),
		listen: fs.String("listen", "", "`address` to listen on, behind the reverse proxy (default \"127.0.0.1:8080\")"),
		public: fs.String("public-url", "", "`URL` people reach the pod at, such as https://pod.example"),
	}
}

func (f flags) load() (*config.Config, error) {
	cfg, err := config.Load(*f.config)
	if err != nil {
		return nil, err
	}
	if *f.data != "" {
		cfg.DataDir = *f.data
	}
	if *f.listen != "" {
		cfg.Listen = *f.listen
	}
	if *f.public != "" {
		cfg.PublicURL = *f.public
	}
	return cfg, cfg.Finish()
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	f := configFlags(fs)
	_ = fs.Parse(args)
	cfg, err := f.load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("opening the database in %s: %w", cfg.DataDir, err)
	}
	defer st.Close()

	// Bind before saying anything, so a port in use fails first.
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if !webui.Built() {
		log.Warn("this binary has no web client: run make web, then build again")
	}
	srv := server.New(cfg, st, log, appVersion(), webui.Handler())
	hs := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	hs.RegisterOnShutdown(srv.Stop)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go pruneSessions(ctx, st, log)
	if err := srv.Prepare(ctx); err != nil {
		return err
	}
	go srv.Run(ctx)

	log.Info("twtxterd listening", "addr", ln.Addr().String(), "url", cfg.PublicURL, "data", cfg.DataDir, "version", appVersion())
	if err := offerSetup(ctx, cfg, st); err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(sctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// offerSetup prints a single-use link to create the first account, while
// there is none. A new link each start; the last one stops working. The
// token is in the fragment, which browsers don't send, so it stays out of
// the proxy's logs.
func offerSetup(ctx context.Context, cfg *config.Config, st *store.Store) error {
	n, err := st.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	token, hash := auth.NewToken()
	if err := st.SetKV(ctx, store.SetupTokenKey, hash); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "\n  This pod has no accounts yet. Open this link to create the first one, an admin:\n\n    %s/setup#token=%s\n\n  It works once, and until the pod restarts.\n\n", cfg.PublicURL, token)
	return nil
}

func pruneSessions(ctx context.Context, st *store.Store, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := st.PruneSessions(ctx); err != nil && ctx.Err() == nil {
			log.Warn("pruning sessions", "err", err)
		} else if n > 0 {
			log.Info("pruned expired sessions", "count", n)
		}
		if n, err := st.PruneApps(ctx); err != nil && ctx.Err() == nil {
			log.Warn("pruning apps", "err", err)
		} else if n > 0 {
			log.Info("disconnected unused apps", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func admin(args []string) error {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("admin "+sub, flag.ExitOnError)
	f := configFlags(fs)
	by := fs.String("by", "", "for invite: whose invite it is (default: the first admin)")
	_ = fs.Parse(args)
	cfg, err := f.load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()

	user := func(i int) (store.User, error) {
		if fs.NArg() <= i {
			return store.User{}, fmt.Errorf("admin %s: which account? Give its nick", sub)
		}
		u, err := st.UserByNick(ctx, fs.Arg(i))
		if errors.Is(err, store.ErrNotFound) {
			return u, fmt.Errorf("no account %q", fs.Arg(i))
		}
		return u, err
	}

	switch sub {
	case "invite":
		var u store.User
		if *by != "" {
			if u, err = st.UserByNick(ctx, *by); err != nil {
				return fmt.Errorf("no account %q", *by)
			}
			u.IsAdmin = true // made from the command line: uses none of their quota
		} else if u, err = st.FirstAdmin(ctx); errors.Is(err, store.ErrNotFound) {
			return errors.New("the pod has no admin yet: open the setup link that `twtxterd serve` prints")
		} else if err != nil {
			return err
		}
		code, hash := auth.NewInviteCode()
		inv, err := st.CreateInvite(ctx, hash, u, time.Now().Add(api.InviteDays*24*time.Hour))
		if err != nil {
			return err
		}
		fmt.Printf("%s/join/%s\n", cfg.PublicURL, code)
		fmt.Fprintf(os.Stderr, "An invite from %s, good once until %s.\n", u.Nick, inv.ExpiresAt.Format("Mon 2 Jan 15:04"))
	case "passwd":
		u, err := user(0)
		if err != nil {
			return err
		}
		pw, _ := auth.NewInviteCode() // readable, and long enough
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		if err := st.SetPassword(ctx, u.ID, hash); err != nil {
			return err
		}
		n, err := st.DeleteSessions(ctx, u.ID, nil)
		if err != nil {
			return err
		}
		fmt.Println(pw)
		fmt.Fprintf(os.Stderr, "That's %s's new password; %d session(s) signed out. They can change it in Settings.\n", u.Nick, n)
	case "promote", "demote":
		u, err := user(0)
		if err != nil {
			return err
		}
		if err := st.SetAdmin(ctx, u.ID, sub == "promote"); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "%s is %s.\n", u.Nick, map[bool]string{true: "an admin", false: "no longer an admin"}[sub == "promote"])
	case "quota":
		u, err := user(0)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(fs.Arg(1))
		if err != nil || n < 0 {
			return errors.New("admin quota <nick> <n>: n is how many more people they may invite")
		}
		if err := st.SetInviteQuota(ctx, u.ID, n); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "%s may invite %d more.\n", u.Nick, n)
	case "users":
		us, err := st.Users(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NICK\tADMIN\tINVITES LEFT\tJOINED")
		for _, u := range us {
			left := strconv.Itoa(u.InviteQuota)
			if u.IsAdmin {
				left = "any"
			}
			fmt.Fprintf(tw, "%s\t%v\t%s\t%s\n", u.Nick, u.IsAdmin, left, u.CreatedAt.Format("2006-01-02"))
		}
		return tw.Flush()
	case "domains":
		ds, err := st.AllDomains(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "DOMAIN\tOWNER\tFEED PATH\tVERIFIED")
		for _, d := range ds {
			verified := "no"
			if d.VerifiedAt != 0 {
				verified = time.UnixMilli(d.VerifiedAt).Format("2006-01-02")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", d.Host, d.Owner, d.FeedPath, verified)
		}
		pds, err := st.PodDomains(ctx)
		if err != nil {
			return err
		}
		for _, d := range pds {
			fmt.Fprintf(tw, "%s\t(pod: %d using)\t/~<nick>/twtxt.txt\t-\n", d.Host, d.Users)
		}
		return tw.Flush()
	case "verify":
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(fs.Arg(0))), ".")
		if host == "" {
			return errors.New("admin verify <host>: which domain? Its owner adds it in their settings first")
		}
		d, err := st.DomainByHost(ctx, host)
		if _, perr := st.PodDomainByHost(ctx, host); perr == nil {
			return fmt.Errorf("%s is one of the pod's domains: it needs no verifying", host)
		}
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("no domain %q: its owner adds it in their settings first", host)
		} else if err != nil {
			return err
		}
		if d.VerifiedAt == 0 {
			if err := st.VerifyDomain(ctx, host, time.Now()); err != nil {
				return err
			}
		}
		fmt.Fprintf(os.Stderr, "%s is verified. It serves its owner's feed now; their feed lists it once they press Verify in their settings, or the pod restarts.\n", host)
	default:
		return fmt.Errorf("unknown admin command %q", sub)
	}
	return nil
}

func migrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	f := configFlags(fs)
	_ = fs.Parse(args)
	cfg, err := f.load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir) // migrates, backing up first
	if err != nil {
		return err
	}
	defer st.Close()
	have, _, err := st.Version(context.Background())
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "The database is at schema %d.\n", have)
	return nil
}

func backup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	f := configFlags(fs)
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return errors.New("backup <file>: where to write the copy")
	}
	cfg, err := f.load()
	if err != nil {
		return err
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Backup(context.Background(), fs.Arg(0)); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Wrote %s.\n", fs.Arg(0))
	return nil
}

func appVersion() string {
	v := version
	if v == "" {
		v = devVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return v + " (" + s.Value[:7] + ")"
			}
		}
	}
	return v
}
