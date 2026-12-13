package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func envOrDefault(name, fallback string) string {
	if val := os.Getenv(name); val != "" {
		return val
	}
	return fallback
}

func welcomeRoute(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"message": "Hello from DevOps Task!",
		"status":  "running",
		"version": envOrDefault("APP_VERSION", "1.0.0"),
	})
}

func healthRoute(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func main() {
	port := envOrDefault("PORT", "8080")
	envName := envOrDefault("ENVIRONMENT", "development")

	var level slog.Level
	_ = level.UnmarshalText([]byte(envOrDefault("LOG_LEVEL", "info")))
	appLog := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).With("env", envName)

	mux := http.NewServeMux()
	mux.HandleFunc("/", welcomeRoute)
	mux.HandleFunc("/health", healthRoute)
	mux.Handle("/metrics", promhttp.HandlerFor(metricsReg, promhttp.HandlerOpts{}))

	srv := &http.Server{
		Addr:    ":" + port,
		Handler: trackRequest(appLog, mux),
	}

	go func() {
		appLog.Info("server starting", "port", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			appLog.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	stopSig := make(chan os.Signal, 1)
	signal.Notify(stopSig, syscall.SIGTERM, syscall.SIGINT)
	<-stopSig

	appLog.Info("shutting down")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	appLog.Info("server stopped")
}
