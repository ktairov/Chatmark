package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"chatmark/internal/desktop"
	"chatmark/internal/localtools"
)

type commandDependencies struct {
	desktop        func(string) error
	task           func([]string) error
	worker         func(io.Reader, io.Writer) error
	initialize     func() error
	diagnostics    func(time.Duration, string) func()
	stdin          io.Reader
	stdout, stderr io.Writer
}

func main() {
	dependencies := commandDependencies{
		desktop: desktop.Run, task: taskCLI, worker: localtools.PDFWorker, diagnostics: memoryDiagnostics,
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr,
		initialize: func() error {
			executable, err := os.Executable()
			if err == nil {
				localtools.PDFExecutable = executable
			}
			return err
		},
	}
	if err := runCommand(os.Args[1:], dependencies); err != nil {
		log.Fatal(err)
	}
}

// Global flags precede the command or workspace. Subcommands parse their own
// remaining flags, and the internal PDF worker has a separate execution path.
func runCommand(args []string, deps commandDependencies) error {
	flags := flag.NewFlagSet("chatmark", flag.ContinueOnError)
	flags.SetOutput(deps.stderr)
	interval := flags.Duration("memstats", 0, "Log Go memory statistics at this interval (for example 5s)")
	profile := flags.String("heap-profile", "", "Write a heap profile on normal exit")
	worker := flags.Bool("extract-pdf-worker", false, "Run the internal PDF extraction worker")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	rest := flags.Args()
	if *worker {
		if len(rest) > 0 || *interval != 0 || *profile != "" {
			return errors.New("The PDF worker does not accept other arguments")
		}
		return deps.worker(deps.stdin, deps.stdout)
	}
	if len(rest) > 1 && !taskCommand(rest[0]) {
		return fmt.Errorf("Expected one workspace path, got %d arguments", len(rest))
	}
	if deps.initialize != nil {
		if err := deps.initialize(); err != nil {
			return err
		}
	}
	stop := deps.diagnostics(*interval, *profile)
	defer stop()
	if len(rest) > 0 && taskCommand(rest[0]) {
		return deps.task(rest)
	}
	workspace := ""
	if len(rest) > 0 {
		workspace = rest[0]
	}
	return deps.desktop(workspace)
}

func taskCommand(name string) bool {
	switch name {
	case "run-task", "scheduler-tick", "scheduler-enable", "scheduler-disable":
		return true
	}
	return false
}
