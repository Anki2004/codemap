package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/Anki2004/codemap/internal/graph"
	"github.com/Anki2004/codemap/internal/scanner"
)

func runGraph(args []string) error {
	fs := flag.NewFlagSet("graph", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	asDot := fs.Bool("dot", false, "output Graphviz DOT (pipe to: dot -Tpng -o graph.png)")
	top := fs.Int("top", 10, "how many entries to show per section")
	filters := addFilterFlags(fs)
	fs.Parse(args)

	if fs.NArg() != 1 {
		return fmt.Errorf("expected exactly one path")
	}
	root := fs.Arg(0)

	opts, err := filters.options(root)
	if err != nil {
		return err
	}
	res, err := scanner.Scan(root, opts)
	if err != nil {
		return err
	}
	g := graph.Build(root, res.Files)

	switch {
	case *asDot:
		fmt.Print(g.DOT())
	case *asJSON:
		// Embedding *graph.Graph flattens its fields into the same JSON object.
		out := struct {
			*graph.Graph
			MostImported []graph.NodeScore `json:"mostImported"`
			EntryPoints  []string          `json:"entryPoints"`
		}{g, g.MostImported(*top), graph.EntryPoints(res.Files)}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	default:
		printGraph(g, res, *top)
	}
	return nil
}

func printGraph(g *graph.Graph, res *scanner.Result, top int) {
	fmt.Printf("%d modules, %d dependencies\n", len(g.Nodes), len(g.Edges))

	fmt.Println("\nStart here (entry points):")
	entries := graph.EntryPoints(res.Files)
	if len(entries) == 0 {
		fmt.Println("  (none detected)")
	}
	for _, e := range entries {
		fmt.Println("  " + e)
	}

	fmt.Println("\nCore modules (most imported by other modules):")
	for _, s := range g.MostImported(top) {
		fmt.Printf("  %3d modules  %3d imports  %s\n", s.FanIn, s.Imports, s.Name)
	}

	fmt.Println("\nStrongest dependencies:")
	for i, e := range g.Edges {
		if i >= top {
			break
		}
		fmt.Printf("  %s -> %s  (%d)\n", e.From, e.To, e.Weight)
	}

	fmt.Println("\nExternal packages:")
	ext := g.TopExternal(top)
	if len(ext) == 0 {
		fmt.Println("  (none)")
	}
	for _, c := range ext {
		fmt.Printf("  %3d  %s\n", c.Count, c.Name)
	}
}