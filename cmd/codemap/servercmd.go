package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Anki2004/codemap/internal/gitstatus"
	"github.com/Anki2004/codemap/internal/model"
	"github.com/Anki2004/codemap/internal/server"
)

// runServe starts the local HTTP API. It always binds to 127.0.0.1, so the
// server is reachable only from this computer.
func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 0, "port to listen on (0 = pick a free one)")
	token := fs.String("token", "", "if set, require 'Authorization: Bearer <token>' on every request except /api/health")
	since := fs.String("since", "1 year ago", `git history window ("" = all history)`)
	filters := addFilterFlags(fs)
	fs.Parse(args)

	if fs.NArg() != 1 {
		return fmt.Errorf("expected exactly one path")
	}
	root, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a directory", root)
	}

	scanOpts, err := filters.options(root)
	if err != nil {
		return err
	}
	srv := server.New(root, model.Options{
		Scan: scanOpts,
		Git:  gitstats.Options{Since: *since},
	}, *token)

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}

	// Stop cleanly on Ctrl+C or when the parent process (the extension) terminates us.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go srv.Warm() // build the map in the background so the first request is fast

	// The extension reads this line to learn which port was chosen.
	fmt.Printf("codemap server listening on http://%s\n", ln.Addr())
	return srv.Serve(ctx, ln)
}