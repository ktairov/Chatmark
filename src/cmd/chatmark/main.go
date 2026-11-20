package main

import (
	"flag"
	"log"

	"chatmark/internal/desktop"
)

func main() {
	flag.Parse()
	if err := desktop.Run(flag.Arg(0)); err != nil {
		log.Fatal(err)
	}
}
