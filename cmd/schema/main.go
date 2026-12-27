package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/philflip12/spikebot/internal/store"
)

func main() {
	path := flag.String("db", "", "local Turso database file (required)")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := initialize(*path); err != nil {
		fmt.Fprintln(os.Stderr, "schema:", err)
		os.Exit(1)
	}
	fmt.Println("Schema ready:", *path)
}

func initialize(path string) error {
	return store.WithSchema(path, true, nil)
}
