package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// AppSettings stores environment configuration for the service.
type AppSettings struct {
	ListenPort     string
	LogSeverity    string
	StageName      string
	ReleaseVersion string
}

// ServiceApp wires HTTP routes, logger, telemetry, and shutdown state.
type ServiceApp struct {
	settings AppSettings
	sink     *slog.Logger
	vault    *TelemetryVault
	stopping atomic.Bool
}

func fetchEnv(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func readAppSettings() AppSettings {
	return AppSettings{
		ListenPort:     fetchEnv("PORT", "8080"),
		LogSeverity:    fetchEnv("LOG_LEVEL", "info"),
		StageName:      fetchEnv("ENVIRONMENT", "development"),
		ReleaseVersion: fetchEnv("APP_VERSION", "1.0.0"),
	}
}

func mapLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func buildJSONLogger(cfg AppSettings) *slog.Logger {
	opts := &slog.HandlerOptions{Level: mapLogLevel(cfg.LogSeverity)}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts)).With(
		"service", "devops-web-server",
		"env", cfg.StageName,
		"version", cfg.ReleaseVersion,
	)
}

func (app *ServiceApp) buildRouter() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", app.handleWelcome)
	mux.HandleFunc("/health", app.handleHealthProbe)
	mux.Handle("/metrics", app.vault.handler())
	return attachTelemetry(app.sink, app.vault, mux)
}

func (app *ServiceApp) handleWelcome(writer http.ResponseWriter, req *http.Request) {
	if req.URL.Path != "/" {
		app.sendJSON(writer, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if req.Method != http.MethodGet {
		app.sendJSON(writer, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	app.sendJSON(writer, http.StatusOK, map[string]string{
		"message": "Hello from DevOps Task!",
		"status":  "running",
		"version": app.settings.ReleaseVersion,
	})
}

func (app *ServiceApp) handleHealthProbe(writer http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		app.sendJSON(writer, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if app.stopping.Load() {
		app.sendJSON(writer, http.StatusServiceUnavailable, map[string]string{"status": "shutting_down"})
		return
	}
	app.sendJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func (app *ServiceApp) sendJSON(writer http.ResponseWriter, statusCode int, payload any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(statusCode)
	if err := json.NewEncoder(writer).Encode(payload); err != nil {
		app.sink.Error("json_encode_error", "error", err.Error())
	}
}

func main() {
	settings := readAppSettings()
	app := &ServiceApp{
		settings: settings,
		sink:     buildJSONLogger(settings),
		vault:    setupTelemetry(),
	}

	httpServer := &http.Server{
		Addr:              ":" + settings.ListenPort,
		Handler:           app.buildRouter(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	sigCtx, cancelSignal := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancelSignal()

	go func() {
		app.sink.Info("server_started", "port", settings.ListenPort)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			app.sink.Error("server_failed", "error", err.Error())
			os.Exit(1)
		}
	}()

	<-sigCtx.Done()
	app.stopping.Store(true)
	app.sink.Info("shutdown_started")

	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelDrain()

	if err := httpServer.Shutdown(drainCtx); err != nil {
		app.sink.Error("shutdown_error", "error", err.Error())
		os.Exit(1)
	}
	app.sink.Info("shutdown_finished")
}
