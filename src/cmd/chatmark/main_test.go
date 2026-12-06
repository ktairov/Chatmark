package main

import (
	"bytes"
	"io"
	"reflect"
	"testing"
	"time"
)

func TestCommandRoutingAndGlobalFlags(t *testing.T) {
	for _, args := range [][]string{{"run-task", "--help"}, {"--memstats=5s", "run-task", "--workspace", "fixture"}, {"--heap-profile=heap.out", "scheduler-tick", "--config", "settings.json"}} {
		t.Run(args[0], func(t *testing.T) {
			var routed []string
			started, stopped := false, false
			deps := commandDependencies{stderr: io.Discard, desktop: func(string) error { t.Fatal("Subcommand was routed to desktop"); return nil }, task: func(args []string) error { routed = args; return nil }, diagnostics: func(time.Duration, string) func() { started = true; return func() { stopped = true } }}
			if err := runCommand(args, deps); err != nil {
				t.Fatal(err)
			}
			command := 0
			for command < len(args) && !taskCommand(args[command]) {
				command++
			}
			if !reflect.DeepEqual(routed, args[command:]) || !started || !stopped {
				t.Fatalf("Incorrect routing: %v", routed)
			}
		})
	}
}

func TestWorkerAndHelpDoNotInitializeDesktop(t *testing.T) {
	for _, args := range [][]string{{"--extract-pdf-worker"}, {"--help"}} {
		invoked := false
		deps := commandDependencies{stderr: io.Discard, stdin: bytes.NewBufferString("PDF"), stdout: io.Discard, worker: func(io.Reader, io.Writer) error { invoked = true; return nil }, initialize: func() error { t.Fatal("Unexpected initialization"); return nil }}
		if err := runCommand(args, deps); err != nil {
			t.Fatal(err)
		}
		if invoked != (args[0] == "--extract-pdf-worker") {
			t.Fatal("Incorrect worker routing")
		}
	}
}

func TestWorkspaceArgumentsAreValidated(t *testing.T) {
	var workspace string
	deps := commandDependencies{stderr: io.Discard, desktop: func(path string) error { workspace = path; return nil }, diagnostics: func(time.Duration, string) func() { return func() {} }}
	if err := runCommand([]string{"./run-task"}, deps); err != nil || workspace != "./run-task" {
		t.Fatal("Explicit workspace path was treated as a command", err)
	}
	if err := runCommand([]string{"one", "two"}, deps); err == nil {
		t.Fatal("Extra arguments were ignored")
	}
}
