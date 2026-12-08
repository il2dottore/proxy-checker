// Command proxyprobe is the single ProxyProbe binary (T1, T6).
package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"
)

const usage = "usage: proxyprobe <api|worker|scheduler|echo|judge>"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches a sub-command and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	_ = stdout
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(stderr, nil))
	switch args[0] {
	case "echo":
		return runEcho(log, stderr)
	case "api", "worker", "scheduler", "judge":
		return notImplemented(stderr, args[0])
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s\n", args[0], usage)
		return 2
	}
}

func notImplemented(stderr io.Writer, cmd string) int {
	fmt.Fprintf(stderr, "%s: not implemented in P0\n", cmd)
	return 2
}

// runEcho serves the echo endpoint (T2.8). Filled in by Task 6.
func runEcho(_ *slog.Logger, stderr io.Writer) int {
	return notImplemented(stderr, "echo")
}
