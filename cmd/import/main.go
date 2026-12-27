package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
)

func main() {
	var opts options
	flag.StringVar(&opts.source, "source", "", "single legacy guild directory named by guild ID")
	flag.StringVar(&opts.db, "db", "", "initialized local Turso database file")
	flag.StringVar(&opts.zone, "time-zone", "America/Chicago", "guild IANA time zone")
	flag.StringVar(&opts.event, "event", "", "Discord event ID for attendance (omit to skip the playing list)")
	flag.Parse()
	if flag.NArg() != 0 || opts.source == "" || opts.db == "" || opts.zone == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "import: %s\n", safe(err.Error()))
		os.Exit(1)
	}
}

func run(opts options) error {
	p, err := preview(opts)
	if err != nil {
		return err
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Println(p.plain())
		fmt.Println("Preview only. Approval requires an interactive terminal.")
		return nil
	}
	result, err := tea.NewProgram(review{plan: p, seen: make(map[string]bool)}, tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	if !result.(review).approved {
		fmt.Println("Import cancelled. No rows written.")
		return nil
	}
	if err := p.apply(); err != nil {
		return err
	}
	status := "Import complete"
	if p.retry {
		status = "Exact retry. No rows written"
	}
	fmt.Printf("%s\n%s\n", status, p.summary())
	return nil
}
