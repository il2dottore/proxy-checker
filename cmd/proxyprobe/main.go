// Command proxyprobe is the single ProxyProbe binary.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"proxyprobe/internal/clientip"
	"proxyprobe/internal/config"
	"proxyprobe/internal/echo"
)

// shutdownTimeout bounds how long an HTTP server may take to stop.
const shutdownTimeout = 5 * time.Second

const usage = "usage: proxyprobe <api|worker|scheduler|echo|judge>"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches a sub-command and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(stderr, nil))
	switch args[0] {
	case "-h", "-help", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return 0
	case "echo":
		return runEcho(log, stderr)
	case "worker":
		return runWorker(log)
	case "api":
		return runAPI(log)
	case "scheduler", "judge":
		return notImplemented(stderr, args[0])
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s\n", args[0], usage)
		return 2
	}
}

func notImplemented(stderr io.Writer, cmd string) int {
	fmt.Fprintf(stderr, "%s: not implemented yet\n", cmd)
	return 2
}

// runEcho serves the echo endpoint until SIGINT/SIGTERM.
func runEcho(log *slog.Logger, _ io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	trusted, err := clientip.ParsePrefixes(cfg.EchoTrustedProxies)
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	srv := &http.Server{
		Addr:              cfg.EchoAddr,
		Handler:           echo.Handler(trusted),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("echo listening", "addr", cfg.EchoAddr)
	select {
	case err := <-errc:
		log.Error("echo", "err", err)
		return 1
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		log.Error("echo shutdown", "err", err)
		return 1
	}
	return 0
}
