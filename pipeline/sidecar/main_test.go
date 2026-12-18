package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/attilagyorffy/liquidsoap-listener-tests/pipeline/events"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func startTestNATS(t *testing.T) (*natsserver.Server, string) {
	t.Helper()
	opts := &natsserver.Options{
		Port:      -1, // random port
		JetStream: true,
		StoreDir:  t.TempDir(),
	}
	ns, err := natsserver.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats server not ready")
	}
	t.Cleanup(ns.Shutdown)
	return ns, ns.ClientURL()
}

func connectTestNATS(t *testing.T, url string) (*nats.Conn, jetstream.JetStream) {
	t.Helper()
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatalf("failed to connect to test NATS: %v", err)
	}
	t.Cleanup(func() { nc.Drain() })

	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("failed to create JetStream context: %v", err)
	}

	ctx := context.Background()
	if _, err := events.EnsureStream(ctx, js); err != nil {
		t.Fatalf("failed to ensure stream: %v", err)
	}

	return nc, js
}

func TestMetadataWebhook(t *testing.T) {
	_, natsURL := startTestNATS(t)
	nc, js := connectTestNATS(t, natsURL)
	_ = nc

	// Subscribe before the request so we don't miss the message.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cons, err := js.CreateOrUpdateConsumer(ctx, events.StreamName, jetstream.ConsumerConfig{
		FilterSubject: events.SubjectPipelineMetadata,
		AckPolicy:     jetstream.AckNonePolicy,
	})
	if err != nil {
		t.Fatalf("failed to create consumer: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(handleMetadata(js)))
	defer srv.Close()

	body := metadataRequest{
		RID:      "42",
		Artist:   "Test Artist",
		Title:    "Test Title",
		Album:    "Test Album",
		Genre:    "Jazz",
		Filename: "/music/test.flac",
	}
	bodyBytes, _ := json.Marshal(body)

	resp, err := http.Post(srv.URL+"/metadata", "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		t.Fatalf("POST /metadata failed: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("expected 204, got %d", resp.StatusCode)
	}

	msgBatch, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("failed to fetch message: %v", err)
	}

	var got events.PipelineMetadata
	for msg := range msgBatch.Messages() {
		if err := json.Unmarshal(msg.Data(), &got); err != nil {
			t.Fatalf("failed to unmarshal message: %v", err)
		}
		break
	}
	if err := msgBatch.Error(); err != nil {
		t.Fatalf("message batch error: %v", err)
	}

	if got.RID != body.RID || got.Artist != body.Artist || got.Title != body.Title {
		t.Errorf("payload mismatch: got %+v, want %+v", got, body)
	}
}

func TestLiveWebhookActive(t *testing.T) {
	_, natsURL := startTestNATS(t)
	nc, js := connectTestNATS(t, natsURL)
	_ = nc

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cons, err := js.CreateOrUpdateConsumer(ctx, events.StreamName, jetstream.ConsumerConfig{
		FilterSubject: events.SubjectLiveDetected,
		AckPolicy:     jetstream.AckNonePolicy,
	})
	if err != nil {
		t.Fatalf("failed to create consumer: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(handleLive(js)))
	defer srv.Close()

	body := liveRequest{Source: "live_1", Active: true}
	bodyBytes, _ := json.Marshal(body)

	resp, err := http.Post(srv.URL+"/live", "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		t.Fatalf("POST /live failed: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("expected 204, got %d", resp.StatusCode)
	}

	msgBatch, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("failed to fetch message: %v", err)
	}

	var got events.LiveSourceDetected
	for msg := range msgBatch.Messages() {
		if err := json.Unmarshal(msg.Data(), &got); err != nil {
			t.Fatalf("failed to unmarshal message: %v", err)
		}
		break
	}
	if err := msgBatch.Error(); err != nil {
		t.Fatalf("message batch error: %v", err)
	}

	if got.Source != "live_1" {
		t.Errorf("expected source live_1, got %q", got.Source)
	}
}

func TestLiveWebhookInactive(t *testing.T) {
	_, natsURL := startTestNATS(t)
	nc, js := connectTestNATS(t, natsURL)
	_ = nc

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cons, err := js.CreateOrUpdateConsumer(ctx, events.StreamName, jetstream.ConsumerConfig{
		FilterSubject: events.SubjectLiveLost,
		AckPolicy:     jetstream.AckNonePolicy,
	})
	if err != nil {
		t.Fatalf("failed to create consumer: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(handleLive(js)))
	defer srv.Close()

	body := liveRequest{Source: "live_1", Active: false}
	bodyBytes, _ := json.Marshal(body)

	resp, err := http.Post(srv.URL+"/live", "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		t.Fatalf("POST /live failed: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("expected 204, got %d", resp.StatusCode)
	}

	msgBatch, err := cons.Fetch(1, jetstream.FetchMaxWait(5*time.Second))
	if err != nil {
		t.Fatalf("failed to fetch message: %v", err)
	}

	var got events.LiveSourceLost
	for msg := range msgBatch.Messages() {
		if err := json.Unmarshal(msg.Data(), &got); err != nil {
			t.Fatalf("failed to unmarshal message: %v", err)
		}
		break
	}
	if err := msgBatch.Error(); err != nil {
		t.Fatalf("message batch error: %v", err)
	}

	if got.Source != "live_1" {
		t.Errorf("expected source live_1, got %q", got.Source)
	}
}

func TestHealth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(handleHealth))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	var got healthResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("failed to decode health response: %v", err)
	}

	if got.Status != "ok" {
		t.Errorf("expected status ok, got %q", got.Status)
	}
}
