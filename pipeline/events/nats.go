package events

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	// StreamName is the JetStream stream shared by all radio services.
	StreamName = "RADIO"

	// SubjectPrefix matches all radio event subjects.
	SubjectPrefix = "radio.>"
)

// EnsureStream creates or updates the RADIO JetStream stream.
// All radio services call this on startup to guarantee the stream exists.
func EnsureStream(ctx context.Context, js jetstream.JetStream) (jetstream.Stream, error) {
	return js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      StreamName,
		Subjects:  []string{SubjectPrefix},
		Retention: jetstream.LimitsPolicy,
		MaxAge:    30 * 24 * time.Hour,
		MaxMsgs:   1_000_000,
		Storage:   jetstream.FileStorage,
		Discard:   jetstream.DiscardOld,
	})
}
