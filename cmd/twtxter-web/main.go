// Command twtxter-web is a self-hosted twtxt pod: a web client for several
// people, which also hosts their feeds.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"

	"git.mills.io/fastidious/twtxter-web/internal/webui"
)

// version is set at release time with -ldflags "-X main.version=…".
var version = ""

const devVersion = "0.1.0-dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		if err := serve(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "twtxter-web:", err)
			os.Exit(1)
		}
	case "version", "--version", "-v":
		fmt.Println("twtxter-web", appVersion())
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "twtxter-web: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: twtxter-web <command> [flags]

Commands:
  serve     run the pod
  version   print the version
`)
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:8080", "address to listen on (behind a reverse proxy)")
	_ = fs.Parse(args)

	if !webui.Built() {
		slog.Warn("this binary has no web client: run make web, then build again")
	}
	mux := http.NewServeMux()
	mux.Handle("/", webui.Handler())

	slog.Info("twtxter-web listening", "addr", *listen, "version", appVersion())
	err := http.ListenAndServe(*listen, mux)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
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
