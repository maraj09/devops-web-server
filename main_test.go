package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func TestWelcomeRoute(t *testing.T) {
	t.Setenv("APP_VERSION", "2.5.0")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	welcomeRoute(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	if body["message"] != "Hello from DevOps Task!" || body["status"] != "running" || body["version"] != "2.5.0" {
		t.Fatalf("unexpected response body: %v", body)
	}

	// Unknown route should return 404
	notFoundReq := httptest.NewRequest(http.MethodGet, "/unknown", nil)
	notFoundRec := httptest.NewRecorder()
	welcomeRoute(notFoundRec, notFoundReq)

	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", notFoundRec.Code)
	}
}

func TestHealthRoute(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	healthRoute(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Body.String() != "ok" {
		t.Fatalf("expected 'ok', got %q", rec.Body.String())
	}
}

func TestMetricsWithMiddleware(t *testing.T) {
	var logBuf bytes.Buffer
	testLog := slog.New(slog.NewJSONHandler(&logBuf, nil))

	mux := http.NewServeMux()
	mux.HandleFunc("/", welcomeRoute)
	mux.Handle("/metrics", promhttp.HandlerFor(metricsReg, promhttp.HandlerOpts{}))

	handler := trackRequest(testLog, mux)

	// Send one success request and one 404 request
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/missing", nil))

	// Scrape /metrics
	metricsRec := httptest.NewRecorder()
	handler.ServeHTTP(metricsRec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if metricsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /metrics, got %d", metricsRec.Code)
	}

	output := metricsRec.Body.String()
	for _, metricName := range []string{
		"http_requests_total",
		"http_errors_total",
		"http_request_duration_seconds",
	} {
		if !strings.Contains(output, metricName) {
			t.Errorf("missing metric %q in /metrics output", metricName)
		}
	}

	if !strings.Contains(logBuf.String(), `"status":404`) {
		t.Errorf("expected 404 JSON log entry, got: %s", logBuf.String())
	}
}

func TestEnvOrDefault(t *testing.T) {
	if got := envOrDefault("UNSET_TEST_VAR", "fallback"); got != "fallback" {
		t.Errorf("expected fallback, got %q", got)
	}

	t.Setenv("CUSTOM_TEST_VAR", "custom")
	if got := envOrDefault("CUSTOM_TEST_VAR", "fallback"); got != "custom" {
		t.Errorf("expected custom, got %q", got)
	}
}
