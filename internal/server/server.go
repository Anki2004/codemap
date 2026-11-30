// Package server exposes a RepoMap over a small local HTTP API. The VS Code
// extension starts `codemap serve` and talks to it.
//
//	GET /api/health                    liveness check (never needs a token)
//	GET /api/map[?refresh=1]           the full RepoMap as JSON (cached)
//	GET /api/file?path=pkg/x.go        one file: content, imports, git history, module deps
//	GET /api/contributors[?path=dir]   who changed code under a folder
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Anki2004/codemap/internal/gitstatus"
	"github.com/Anki2004/codemap/internal/model"
	"github.com/Anki2004/codemap/internal/parser"
	"github.com/Anki2004/codemap/internal/scanner"
)

// maxFileBytes caps how much of a single file /api/file returns.
const maxFileBytes = 1 << 20 // 1 MiB

// Server serves one repository.
type Server struct {
	root  string
	opts  model.Options
	token string // if non-empty, requests need "Authorization: Bearer <token>"

	// Logf receives one line per request. Replace it to silence or redirect logs.
	Logf func(format string, args ...any)

	mu     sync.RWMutex
	cached *model.RepoMap
}

// New creates a Server for root. The RepoMap is built lazily on first use.
func New(root string, opts model.Options, token string) *Server {
	return &Server{root: root, opts: opts, token: token, Logf: log.Printf}
}

// Warm builds the RepoMap now so the first real request is fast.
func (s *Server) Warm() { _, _ = s.repoMap(false) }

// repoMap returns the cached RepoMap, building it if needed or if refresh is true.
func (s *Server) repoMap(refresh bool) (*model.RepoMap, error) {
	if !refresh {
		s.mu.RLock()
		m := s.cached
		s.mu.RUnlock()
		if m != nil {
			return m, nil
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Another request may have built it while we waited for the lock.
	if !refresh && s.cached != nil {
		return s.cached, nil
	}
	m, err := model.Build(s.root, s.opts)
	if err != nil {
		return nil, err
	}
	s.cached = m
	return m, nil
}

// Handler returns the HTTP handler with logging and authentication applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/map", s.handleMap)
	mux.HandleFunc("GET /api/file", s.handleFile)
	mux.HandleFunc("GET /api/contributors", s.handleContributors)
	return s.logging(s.auth(mux))
}

// Serve runs the server on ln until ctx is cancelled, then shuts down
// gracefully (in-flight requests get up to 5 seconds to finish).
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// ---- handlers --------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMap(w http.ResponseWriter, r *http.Request) {
	m, err := s.repoMap(r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

type fileResponse struct {
	scanner.FileInfo                     // embedded: its fields appear at the top level of the JSON
	Content          string              `json:"content"`
	Truncated        bool                `json:"truncated"`
	Imports          []string            `json:"imports"`
	DependsOn        []string            `json:"dependsOn"` // modules this file's folder imports
	UsedBy           []string            `json:"usedBy"`    // modules that import this file's folder
	Git              *gitstats.FileStats `json:"git,omitempty"`
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	raw := strings.ReplaceAll(r.URL.Query().Get("path"), `\`, "/")
	if raw == "" {
		writeError(w, http.StatusBadRequest, "missing ?path=")
		return
	}

	m, err := s.repoMap(false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// SECURITY: only paths that the scanner itself found are served. A request
	// for "../../etc/passwd", an absolute path, or an ignored file is simply
	// not in the set, so it is a 404 and never touches the disk.
	fi, ok := m.File(path.Clean(raw))
	if !ok {
		writeError(w, http.StatusNotFound, "file not found in scanned set")
		return
	}

	f, err := os.Open(filepath.Join(s.root, filepath.FromSlash(fi.Path)))
	if err != nil {
		writeError(w, http.StatusNotFound, "file cannot be read")
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read failed")
		return
	}
	truncated := len(data) > maxFileBytes
	if truncated {
		data = data[:maxFileBytes]
	}

	resp := fileResponse{
		FileInfo:  fi,
		Content:   string(data),
		Truncated: truncated,
		Imports:   []string{},
		DependsOn: []string{},
		UsedBy:    []string{},
	}
	if p := parser.ForLanguage(fi.Language); p != nil {
		if imports, _ := p.Imports(fi.Path, data); imports != nil {
			resp.Imports = imports
		}
	}
	dir := path.Dir(fi.Path)
	for _, e := range m.Graph.Edges {
		if e.From == dir {
			resp.DependsOn = append(resp.DependsOn, e.To)
		}
		if e.To == dir {
			resp.UsedBy = append(resp.UsedBy, e.From)
		}
	}
	if m.Stats != nil {
		resp.Git = m.Stats.Files[fi.Path]
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleContributors(w http.ResponseWriter, r *http.Request) {
	m, err := s.repoMap(false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if m.Stats == nil {
		writeError(w, http.StatusNotFound, "git history not available: "+m.GitError)
		return
	}
	// dir is only compared against paths in the history; it never touches the disk.
	writeJSON(w, http.StatusOK, m.Stats.Contributors(r.URL.Query().Get("path"), 10))
}

// ---- middleware ------------------------------------------------------------
// Middleware is a function that wraps an http.Handler and returns a new one.

// auth requires the bearer token (when one is configured) on everything
// except /api/health.
func (s *Server) auth(next http.Handler) http.Handler {
	if s.token == "" {
		return next
	}
	want := []byte("Bearer " + s.token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			got := []byte(r.Header.Get("Authorization"))
			// Constant-time compare: the time taken must not reveal how many
			// leading characters of a guessed token were right.
			if subtle.ConstantTimeCompare(got, want) != 1 {
				writeError(w, http.StatusUnauthorized, "missing or invalid token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// statusRecorder remembers the status code a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if s.Logf != nil {
			s.Logf("%s %s -> %d (%v)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

// ---- helpers ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}