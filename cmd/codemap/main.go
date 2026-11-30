// Command codemap scans a repository and prints a quick overview of it.
//
// Usage:
//
//	codemap scan [--json] [--top N] [--ext go,py] [--workers N] [--no-gitignore] <path>
//	codemap tree [--ext go,py] [--workers N] [--no-gitignore] <path>
//	codemap graph [--json|--dot] [--top N] [--ext go,py] [--workers N] [--no-gitignore] <path>
//	codemap hotspots [--top N] [--since "1 year ago"] [--ext go,py] [--no-gitignore] <path>
//	codemap map [--top N] [--since "1 year ago"] [--ext go,py] [--no-gitignore] <path>
//	codemap serve [--port N] [--token T] [--since "1 year ago"] [--ext go,py] <path>
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/Anki2004/codemap/internal/gitignore"
	"github.com/Anki2004/codemap/internal/scanner"
	"github.com/Anki2004/codemap/internal/tree"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "scan":
		err = runScan(os.Args[2:])
	case "tree":
		err = runTree(os.Args[2:])
	case "graph":
		err = runGraph(os.Args[2:])
	case "map":
		err = runMap(os.Args[2:])
	case "hotspots":
		err = runHotspots(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  codemap scan [--json] [--top N] [--ext go,py] [--workers N] [--no-gitignore] <path>
  codemap tree [--ext go,py] [--workers N] [--no-gitignore] <path>
  codemap graph [--json|--dot] [--top N] [--ext go,py] [--workers N] [--no-gitignore] <path>
  codemap hotspots [--top N] [--since "1 year ago"] [--ext go,py] [--no-gitignore] <path>
  codemap map [--top N] [--since "1 year ago"] [--ext go,py] [--no-gitignore] <path>
  codemap serve [--port N] [--token T] [--since "1 year ago"] [--ext go,py] <path>`)
}

// filterFlags are shared by every command that scans a repo.
type filterFlags struct {
	ext         *string
	noGitignore *bool
	workers     *int
}

func addFilterFlags(fs *flag.FlagSet) filterFlags {
	return filterFlags{
		ext:         fs.String("ext", "", "only include these extensions, comma-separated (e.g. go,py)"),
		noGitignore: fs.Bool("no-gitignore", false, "do not apply the repo's .gitignore"),
		workers:     fs.Int("workers", 0, "parallel workers (0 = one per CPU, 1 = sequential)"),
	}
}

// options turns the parsed flags into scanner.Options for the given root.
func (f filterFlags) options(root string) (scanner.Options, error) {
	opts := scanner.Options{Exts: scanner.ParseExts(*f.ext), Workers: *f.workers}
	if !*f.noGitignore {
		m, err := gitignore.Load(filepath.Join(root, ".gitignore"))
		if err != nil {
			return opts, err
		}
		opts.Gitignore = m
	}
	return opts, nil
}

func runScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	top := fs.Int("top", 10, "number of largest files to show")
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
	start := time.Now()
	res, err := scanner.Scan(root, opts)
	if err != nil {
		return err
	}
	// Timing goes to stderr so --json output on stdout stays machine-readable.
	fmt.Fprintf(os.Stderr, "scanned %d files in %v (workers=%d)\n",
		len(res.Files), time.Since(start).Round(time.Millisecond), effectiveWorkers(opts.Workers))

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}

	printSummary(res, *top)
	return nil
}

func runTree(args []string) error {
	fs := flag.NewFlagSet("tree", flag.ExitOnError)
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

	paths := make([]string, 0, len(res.Files))
	for _, f := range res.Files {
		paths = append(paths, f.Path)
	}

	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	fmt.Print(tree.Build(filepath.Base(abs), paths).Render())
	return nil
}

// effectiveWorkers reports how many workers a scan with the given setting uses.
func effectiveWorkers(n int) int {
	if n <= 0 {
		return runtime.NumCPU()
	}
	return n
}

func printSummary(res *scanner.Result, top int) {
	fmt.Printf("Scanned %s\n", res.Root)
	fmt.Printf("%d files, %d lines\n\n", len(res.Files), res.TotalLines)

	// Languages sorted by line count.
	type kv struct {
		lang  string
		lines int
	}
	var langs []kv
	for l, n := range res.ByLanguage {
		langs = append(langs, kv{l, n})
	}
	sort.Slice(langs, func(i, j int) bool { return langs[i].lines > langs[j].lines })

	fmt.Println("Languages:")
	for _, l := range langs {
		pct := 0.0
		if res.TotalLines > 0 {
			pct = float64(l.lines) / float64(res.TotalLines) * 100
		}
		fmt.Printf("  %-12s %7d lines  (%.1f%%)\n", l.lang, l.lines, pct)
	}

	fmt.Printf("\nLargest files:\n")
	for i, f := range res.Files {
		if i >= top {
			break
		}
		fmt.Printf("  %6d  %s\n", f.Lines, f.Path)
	}
}