package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/Anki2004/codemap/internal/gitstatus"
	"github.com/Anki2004/codemap/internal/model"
)

// buildModel is shared by every command that needs scan + graph + git history.
func buildModel(root string, filters filterFlags, since string, top int) (*model.RepoMap, error) {
	scanOpts, err := filters.options(root)
	if err != nil {
		return nil, err
	}
	return model.Build(root, model.Options{
		Scan: scanOpts,
		Git:  gitstats.Options{Since: since},
		Top:  top,
	})
}

// runMap prints the full RepoMap as JSON: the contract every front end uses.
func runMap(args []string) error {
	fs := flag.NewFlagSet("map", flag.ExitOnError)
	since := fs.String("since", "1 year ago", `git history window, e.g. "6 months ago" ("" = all history)`)
	top := fs.Int("top", 10, "length of ranked lists")
	filters := addFilterFlags(fs)
	fs.Parse(args)

	if fs.NArg() != 1 {
		return fmt.Errorf("expected exactly one path")
	}
	m, err := buildModel(fs.Arg(0), filters, *since, *top)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(m)
}

func runHotspots(args []string) error {
	fs := flag.NewFlagSet("hotspots", flag.ExitOnError)
	since := fs.String("since", "1 year ago", `git history window, e.g. "6 months ago" ("" = all history)`)
	top := fs.Int("top", 10, "how many hotspots and contributors to show")
	filters := addFilterFlags(fs)
	fs.Parse(args)

	if fs.NArg() != 1 {
		return fmt.Errorf("expected exactly one path")
	}
	m, err := buildModel(fs.Arg(0), filters, *since, *top)
	if err != nil {
		return err
	}
	printHotspots(m)
	return nil
}

func printHotspots(m *model.RepoMap) {
	if !m.GitAvailable {
		fmt.Printf("No git history available: %s\n", m.GitError)
		return
	}
	fmt.Printf("%d commits analysed\n", m.Commits)
	if len(m.Hotspots) == 0 {
		fmt.Println("\nNo changes to analyse in this time window (a --depth 1 clone has only one commit).")
		return
	}

	fmt.Println("\nHotspots (changed often AND large: read carefully, change carefully):")
	fmt.Printf("  %8s  %7s  %6s  %s\n", "score", "commits", "lines", "file")
	for _, h := range m.Hotspots {
		fmt.Printf("  %8.0f  %7d  %6d  %s\n", h.Score, h.Commits, h.Lines, h.Path)
	}

	fmt.Println("\nTop contributors (who to ask), by number of file edits:")
	for _, c := range m.Contributors {
		fmt.Printf("  %6d edits  %4d files  %s\n", c.Changes, c.Files, c.Name)
	}
}