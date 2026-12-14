package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/spy4x/zond/internal/probe"
)

const goodDelay = 20 * time.Millisecond

func newTestServer(t *testing.T) *Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) {
		// A measurable delay, so latency tests can tell a real number from zero.
		time.Sleep(goodDelay)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /ko", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	upstream := httptest.NewServer(mux)
	t.Cleanup(upstream.Close)

	return New(Config{
		Targets: []probe.Target{
			{Name: "good", URL: upstream.URL + "/ok", Timeout: time.Second},
			{Name: "bad", URL: upstream.URL + "/ko", Timeout: time.Second},
		},
		Checker: probe.New(),
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func TestHandleOneOK(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/health/good", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "ok" {
		t.Errorf("body = %q, want ok", got)
	}
}

func TestHandleOneKO(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/health/bad", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "unreachable" {
		t.Errorf("body = %q, want unreachable", got)
	}
}

func TestHandleOneUnknown(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/health/nope", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestHandleAllMixed(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 (one KO)", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "OK good") {
		t.Errorf("body missing 'OK good': %q", body)
	}
	if !strings.Contains(body, "KO bad") {
		t.Errorf("body missing 'KO bad': %q", body)
	}
}

func TestHandleRoot(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

func getJSON(t *testing.T, s *Server, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v: %q", err, rec.Body.String())
	}
	return rec, body
}

func assertTarget(t *testing.T, got map[string]any, name string, ok bool, minMS float64) {
	t.Helper()
	if got["name"] != name || got["ok"] != ok {
		t.Errorf("target = %v, want name %q ok %v", got, name, ok)
	}
	ms, isNum := got["latency_ms"].(float64)
	if !isNum || ms < minMS || ms != float64(int64(ms)) {
		t.Errorf("latency_ms = %v, want an integer >= %v", got["latency_ms"], minMS)
	}
}

func TestHandleOneJSONOKCarriesLatencyWith200(t *testing.T) {
	rec, body := getJSON(t, newTestServer(t), "/health/good")
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	assertTarget(t, body, "good", true, float64(goodDelay.Milliseconds()))
}

func TestHandleOneJSONKOCarriesLatencyWith503(t *testing.T) {
	rec, body := getJSON(t, newTestServer(t), "/health/bad")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	assertTarget(t, body, "bad", false, 0)
}

func TestHandleOneJSONUnknownStays404(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health/nope", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	newTestServer(t).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestHandleAllJSONListsLatencyPerTargetWith503(t *testing.T) {
	for _, path := range []string{"/health", "/"} {
		t.Run(path, func(t *testing.T) {
			rec, body := getJSON(t, newTestServer(t), path)
			if rec.Code != http.StatusServiceUnavailable {
				t.Errorf("status = %d, want 503 (one KO)", rec.Code)
			}
			if body["ok"] != false {
				t.Errorf("ok = %v, want false", body["ok"])
			}
			targets, _ := body["targets"].([]any)
			if len(targets) != 2 {
				t.Fatalf("targets = %v, want 2", body["targets"])
			}
			assertTarget(t, targets[0].(map[string]any), "good", true, float64(goodDelay.Milliseconds()))
			assertTarget(t, targets[1].(map[string]any), "bad", false, 0)
		})
	}
}

func TestHandleAllJSONAllHealthyIs200(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	s := New(Config{
		Targets: []probe.Target{{Name: "a", URL: upstream.URL, Timeout: time.Second}},
		Checker: probe.New(),
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	rec, body := getJSON(t, s, "/health")
	if rec.Code != http.StatusOK || body["ok"] != true {
		t.Errorf("status = %d ok = %v, want 200 true", rec.Code, body["ok"])
	}
}

func TestHandleAllPlainTextUnchangedWithoutAccept(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newTestServer(t).Handler().ServeHTTP(rec, req)
	if got := rec.Body.String(); got != "OK good\nKO bad\n" {
		t.Errorf("body = %q, want the plain-text lines without latency", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/plain", ct)
	}
}

func TestHandleAllPlainTextWhenAcceptListsJSONAmongOthers(t *testing.T) {
	for _, accept := range []string{"application/json, text/plain, */*", "application/json;q=0"} {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("Accept", accept)
		rec := httptest.NewRecorder()
		newTestServer(t).Handler().ServeHTTP(rec, req)
		if got := rec.Body.String(); got != "OK good\nKO bad\n" {
			t.Errorf("Accept %q: body = %q, want the plain-text lines", accept, got)
		}
	}
}

func TestNotFound(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/wat", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestWriteTimeoutCoversSlowestProbe(t *testing.T) {
	targets := []probe.Target{
		{Name: "fast", Timeout: time.Second},
		{Name: "slow", Timeout: 20 * time.Second},
	}
	got := WriteTimeout(targets)
	if worst := overallTimeout(targets); got <= worst {
		t.Fatalf("WriteTimeout = %v, want more than the handler's worst case %v", got, worst)
	}
}

// A probe that outlives its target timeout must still produce a 503 over a
// real connection when the server uses WriteTimeout, never a dropped one.
func TestSlowTargetAnswersOverRealServer(t *testing.T) {
	block := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-block
	}))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() { close(block) })

	targets := []probe.Target{{Name: "slow", URL: upstream.URL, Timeout: 300 * time.Millisecond}}
	srv := New(Config{
		Targets: targets,
		Checker: probe.New(),
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	front := httptest.NewUnstartedServer(srv.Handler())
	front.Config.WriteTimeout = WriteTimeout(targets)
	front.Start()
	t.Cleanup(front.Close)

	resp, err := http.Get(front.URL + "/health/slow")
	if err != nil {
		t.Fatalf("connection dropped: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusServiceUnavailable || string(body) != "unreachable\n" {
		t.Fatalf("got %d %q, want 503 unreachable", resp.StatusCode, body)
	}
}
