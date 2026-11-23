package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"chatmark/internal/settings"
	"chatmark/internal/tasks"
	"chatmark/internal/workspace"
)

func taskCLI(args []string) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	config := flags.String("config", "", "settings.json file used by the scheduler")
	var root, id *string
	var scheduled *bool
	var due *int64
	switch args[0] {
	case "run-task":
		root = flags.String("workspace", "", "workspace folder")
		id = flags.String("task", "", "saved task UUID")
		scheduled = flags.Bool("scheduled", false, "run the current eligible schedule slot")
		due = flags.Int64("due-slot", 0, "schedule slot as a Unix timestamp")
	case "scheduler-tick":
		root = flags.String("workspace", "", "restrict the tick to one workspace")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("Unexpected positional arguments")
	}
	if *config == "" {
		var err error
		*config, err = settings.ConfigPath()
		if err != nil {
			return err
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch args[0] {
	case "scheduler-enable", "scheduler-disable":
		return tasks.SetRegistration(*config, args[0] == "scheduler-enable")
	case "scheduler-tick":
		return tasks.Tick(ctx, *config, *root)
	case "run-task":
		if *root == "" || *id == "" {
			return errors.New("--workspace and --task are required")
		}
		if *due != 0 && !*scheduled {
			return errors.New("--due-slot requires --scheduled")
		}
		store, err := workspace.Open(*root)
		if err != nil {
			return err
		}
		prefs, err := settings.Load(*config)
		if err != nil {
			return err
		}
		slot := time.Time{}
		if *scheduled {
			if !tasks.Ready() {
				return nil
			}
			if *due != 0 {
				slot = time.Unix(*due, 0)
			} else {
				slot, err = tasks.CurrentSlot(store, *id, time.Now())
				if err != nil {
					return err
				}
			}
		}
		run, err := tasks.Run(ctx, store, prefs, *config, *id, slot)
		if err != nil {
			return err
		}
		if err := json.NewEncoder(os.Stdout).Encode(run); err != nil {
			return err
		}
		if run.Error != nil {
			return fmt.Errorf("Task %s: %s", run.Status, *run.Error)
		}
		return nil
	}
	return errors.New("Unknown task command")
}
