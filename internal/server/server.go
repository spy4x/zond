// Package server exposes the HTTP handlers for Zond.
//
// Endpoints:
//
//	GET /health/{name}  — check a single target; 200/503/404
//	GET /health         — list all targets with overall 200 or 503
//	GET /               — alias for /health
//
// A request with `Accept: application/json` gets the same status codes
// with a JSON body that adds each target's probe latency in milliseconds.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/spy4x/zond/internal/probe"
)

// Config holds the dependencies needed to construct a Server.
type Config struct {
	Targets []probe.Target
	Checker *probe.Checker
	Logger  *slog.Logger
}

// Server is the HTTP entry point.
type Server struct {
	cfg    Config
	mux    *http.ServeMux
	byName map[string]probe.Target
}

// New constructs a Server with all routes registered.
func New(cfg Config) *Server {
	s := &Server{
		cfg:    cfg,
		mux:    http.NewServeMux(),
		byName: make(map[string]probe.Target, len(cfg.Targets)),
	}
	for _, t := range cfg.Targets {
		s.byName[t.Name] = t
	}

	s.mux.HandleFunc("GET /health/{name}", s.handleOne)
	s.mux.HandleFunc("GET /health", s.handleAll)
	s.mux.HandleFunc("GET /{$}", s.handleAll) // exact "/" only
	return s
}

// Handler returns the registered http.Handler.
func (s *Server) Handler() http.Handler { return s.mux }

// overallTimeout returns the upper bound for fan-out probes —
// the longest per-target timeout plus a small safety margin.
// Used to construct a context that survives client disconnect
// so probes can still report accurate results.
func overallTimeout(targets []probe.Target) time.Duration {
	return probe.MaxTimeout(targets) + time.Second
}

// writeHeadroom is the time WriteTimeout leaves after the probes' deadline
// for building and writing the answer.
const writeHeadroom = 4 * time.Second

// WriteTimeout returns the http.Server WriteTimeout that lets every handler
// answer: the probe deadline (overallTimeout) plus writeHeadroom, so
// MaxTimeout + 5s. Both handlers are bounded by overallTimeout, since
// GET /health probes targets in parallel and GET /health/{name} probes one.
func WriteTimeout(targets []probe.Target) time.Duration {
	return overallTimeout(targets) + writeHeadroom
}

func (s *Server) handleOne(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	target, ok := s.byName[name]
	if !ok {
		http.Error(w, fmt.Sprintf("unknown target: %s", name), http.StatusNotFound)
		return
	}

	// Detach probe lifetime from the request: a slow client cancelling
	// the request must not register as "all targets down".
	ctx, cancel := context.WithTimeout(context.Background(), overallTimeout(s.cfg.Targets))
	defer cancel()

	res := s.cfg.Checker.Check(ctx, target.Name, target.URL, target.Timeout)
	if wantsJSON(r) {
		writeJSON(w, res.OK, toJSON(res))
		return
	}
	writeProbeResult(w, res)
}

func (s *Server) handleAll(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), overallTimeout(s.cfg.Targets))
	defer cancel()

	results := s.cfg.Checker.CheckAll(ctx, s.cfg.Targets)

	allOK := true
	for _, res := range results {
		if !res.OK {
			allOK = false
		}
	}

	if wantsJSON(r) {
		body := allJSON{OK: allOK, Targets: make([]resultJSON, len(results))}
		for i, res := range results {
			body.Targets[i] = toJSON(res)
		}
		writeJSON(w, allOK, body)
		return
	}

	var b strings.Builder
	for _, res := range results {
		status := "KO"
		if res.OK {
			status = "OK"
		}
		b.WriteString(status)
		b.WriteByte(' ')
		b.WriteString(res.Name)
		b.WriteByte('\n')
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if !allOK {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_, _ = w.Write([]byte(b.String()))
}

// resultJSON is one target in a JSON answer.
type resultJSON struct {
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
}

// allJSON is the JSON answer of GET /health and GET /.
type allJSON struct {
	OK      bool         `json:"ok"`
	Targets []resultJSON `json:"targets"`
}

func toJSON(res probe.Result) resultJSON {
	return resultJSON{Name: res.Name, OK: res.OK, LatencyMS: res.Latency.Milliseconds()}
}

// wantsJSON reports whether the Accept header asks for JSON alone. A header
// that lists other types too (an HTTP library's default) or adds parameters
// keeps the plain text that monitors already parse.
func wantsJSON(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get("Accept")) == "application/json"
}

// writeJSON writes body as JSON with 200 when ok, else 503: the same
// status codes as the plain-text answers.
func writeJSON(w http.ResponseWriter, ok bool, body any) {
	w.Header().Set("Content-Type", "application/json")
	if !ok {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(body)
}

func writeProbeResult(w http.ResponseWriter, res probe.Result) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if res.OK {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "ok\n")
		return
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = fmt.Fprint(w, "unreachable\n")
}
