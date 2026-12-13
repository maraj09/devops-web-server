package main

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

type codeCapture struct {
	http.ResponseWriter
	status int
}

func (c *codeCapture) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func safeRouteLabel(rawPath string) string {
	if rawPath == "/" || rawPath == "/health" || rawPath == "/metrics" {
		return rawPath
	}
	return "/other"
}

func trackRequest(appLog *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		capWriter := &codeCapture{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(capWriter, r)

		duration := time.Since(started)
		route := safeRouteLabel(r.URL.Path)
		statusText := strconv.Itoa(capWriter.status)

		reqHits.WithLabelValues(route, r.Method, statusText).Inc()
		reqTiming.WithLabelValues(route, r.Method).Observe(duration.Seconds())

		if capWriter.status >= 400 {
			errHits.WithLabelValues(route, statusText).Inc()
		}

		if capWriter.status >= 500 {
			appLog.Error("request", "method", r.Method, "path", r.URL.Path, "status", capWriter.status, "duration_ms", duration.Milliseconds())
		} else if capWriter.status >= 400 {
			appLog.Warn("request", "method", r.Method, "path", r.URL.Path, "status", capWriter.status, "duration_ms", duration.Milliseconds())
		} else {
			appLog.Info("request", "method", r.Method, "path", r.URL.Path, "status", capWriter.status, "duration_ms", duration.Milliseconds())
		}
	})
}
