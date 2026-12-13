package main

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// ResponseSpy captures the HTTP status code written by a handler.
type ResponseSpy struct {
	http.ResponseWriter
	httpCode int
}

func (spy *ResponseSpy) WriteHeader(code int) {
	spy.httpCode = code
	spy.ResponseWriter.WriteHeader(code)
}

func (spy *ResponseSpy) Write(chunk []byte) (int, error) {
	if spy.httpCode == 0 {
		spy.httpCode = http.StatusOK
	}
	return spy.ResponseWriter.Write(chunk)
}

func bucketPath(rawPath string) string {
	switch rawPath {
	case "/", "/health", "/metrics":
		return rawPath
	default:
		return "/other"
	}
}

func attachTelemetry(sink *slog.Logger, vault *TelemetryVault, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		startedAt := time.Now()
		spy := &ResponseSpy{ResponseWriter: writer, httpCode: http.StatusOK}

		next.ServeHTTP(spy, req)

		elapsed := time.Since(startedAt)
		routeKey := bucketPath(req.URL.Path)
		codeLabel := strconv.Itoa(spy.httpCode)

		vault.reqTotal.WithLabelValues(routeKey, req.Method, codeLabel).Inc()
		vault.latencyHist.WithLabelValues(routeKey, req.Method).Observe(elapsed.Seconds())

		if spy.httpCode >= http.StatusBadRequest {
			vault.errTotal.WithLabelValues(routeKey, codeLabel).Inc()
		}

		severity := slog.LevelInfo
		if spy.httpCode >= http.StatusInternalServerError {
			severity = slog.LevelError
		} else if spy.httpCode >= http.StatusBadRequest {
			severity = slog.LevelWarn
		}

		sink.Log(req.Context(), severity, "http_request",
			"method", req.Method,
			"path", req.URL.Path,
			"status", spy.httpCode,
			"duration_ms", float64(elapsed.Microseconds())/1000.0,
		)
	})
}
