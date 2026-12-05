package main

import (
	"flag"
	"log"
	"os"

	"chatmark/internal/desktop"
	"chatmark/internal/localtools"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--extract-pdf-worker" {
		if err := localtools.PDFWorker(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	localtools.PDFExecutable = executable
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "run-task", "scheduler-tick", "scheduler-enable", "scheduler-disable":
			if err := taskCLI(os.Args[1:]); err != nil {
				log.Fatal(err)
			}
			return
		}
	}
	memstats := flag.Duration("memstats", 0, "Log Go memory statistics at this interval (for example 5s)")
	heapProfile := flag.String("heap-profile", "", "Write a heap profile on normal exit")
	flag.Parse()
	stopMemory := memoryDiagnostics(*memstats, *heapProfile)
	defer stopMemory()
	if err := desktop.Run(flag.Arg(0)); err != nil {
		log.Fatal(err)
	}
}
