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

	"github.com/attilagyorffy/liquidsoap-listener-tests/pipeline/events"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
)

func main() {
	natsURL := envOrDefault("NATS_URL", "nats://nats:4222")
	listenPort := envOrDefault("LISTEN_PORT", "8080")
	logLevel := envOrDefault("LOG_LEVEL", "info")

	setupLogging(logLevel)

	nc, err := nats.Connect(natsURL)
	if err != nil {
		slog.Error("failed to connect to NATS", "url", natsURL, "error", err)
		os.Exit(1)
	}
	defer nc.Drain()

	js, err := jetstream.New(nc)
	if err != nil {
		slog.Error("failed to create JetStream context", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := events.EnsureStream(ctx, js); err != nil {
		slog.Error("failed to ensure RADIO stream", "error", err)
		os.Exit(1)
	}
	slog.Info("RADIO JetStream stream ready")

	mux := http.NewServeMux()
	mux.HandleFunc("POST /metadata", handleMetadata(js))
	mux.HandleFunc("POST /live", handleLive(js))
	mux.HandleFunc("GET /health", handleHealth)

	srv := &http.Server{
		Addr:    ":" + listenPort,
		Handler: mux,
	}

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		slog.Info("HTTP server starting", "port", listenPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	})

	g.Go(func() error {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		select {
		case sig := <-sigCh:
			slog.Info("received signal, shutting down", "signal", sig)
		case <-gctx.Done():
		}

		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()

		if err := srv.Shutdown(shutCtx); err != nil {
			slog.Error("HTTP server shutdown error", "error", err)
		}
		cancel()
		return nil
	})

	if err := g.Wait(); err != nil {
		slog.Error("sidecar error", "error", err)
		os.Exit(1)
	}
	slog.Info("sidecar stopped")
}

// metadataRequest is the JSON body sent by Liquidsoap's on_metadata webhook.
type metadataRequest struct {
	RID      string `json:"rid"`
	Artist   string `json:"artist"`
	Title    string `json:"title"`
	Album    string `json:"album"`
	Genre    string `json:"genre"`
	Filename string `json:"filename"`
}

// liveRequest is the JSON body sent by Liquidsoap's live state webhook.
type liveRequest struct {
	Source string `json:"source"`
	Active bool   `json:"active"`
}

func handleMetadata(js jetstream.JetStream) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req metadataRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			slog.Warn("failed to decode metadata request", "error", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		evt := events.PipelineMetadata{
			RID:      req.RID,
			Artist:   req.Artist,
			Title:    req.Title,
			Album:    req.Album,
			Genre:    req.Genre,
			Filename: req.Filename,
		}

		payload, err := json.Marshal(evt)
		if err != nil {
			slog.Error("failed to marshal PipelineMetadata", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := js.Publish(r.Context(), events.SubjectPipelineMetadata, payload); err != nil {
			slog.Error("failed to publish PipelineMetadata", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		slog.Info("published metadata event", "artist", evt.Artist, "title", evt.Title)
		w.WriteHeader(http.StatusNoContent)
	}
}

func handleLive(js jetstream.JetStream) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req liveRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			slog.Warn("failed to decode live request", "error", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		var (
			payload []byte
			subject string
			err     error
		)

		if req.Active {
			evt := events.LiveSourceDetected{Source: req.Source}
			payload, err = json.Marshal(evt)
			subject = events.SubjectLiveDetected
		} else {
			evt := events.LiveSourceLost{Source: req.Source}
			payload, err = json.Marshal(evt)
			subject = events.SubjectLiveLost
		}

		if err != nil {
			slog.Error("failed to marshal live event", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := js.Publish(r.Context(), subject, payload); err != nil {
			slog.Error("failed to publish live event", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		slog.Info("published live event", "source", req.Source, "active", req.Active)
		w.WriteHeader(http.StatusNoContent)
	}
}

// healthResponse is the JSON body for the health endpoint.
type healthResponse struct {
	Status string `json:"status"`
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(healthResponse{Status: "ok"})
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func setupLogging(level string) {
	var lvl slog.Level
	switch level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})))
}
