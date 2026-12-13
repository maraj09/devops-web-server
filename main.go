package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func welcomeRoute(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	appVer := os.Getenv("APP_VERSION")
	if appVer == "" {
		appVer = "1.0.0"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"message": "Hello from DevOps Task!",
		"status":  "running",
		"version": appVer,
	})
}

func healthRoute(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	envName := os.Getenv("ENVIRONMENT")
	if envName == "" {
		envName = "development"
	}

	var level slog.Level
	_ = level.UnmarshalText([]byte(os.Getenv("LOG_LEVEL")))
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
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		appLog.Info("shutting down")
		_ = srv.Shutdown(context.Background())
	}()

	appLog.Info("server starting", "port", port)
	_ = srv.ListenAndServe()
	appLog.Info("server stopped")
}
