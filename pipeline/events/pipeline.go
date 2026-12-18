// Package events defines typed NATS event payloads for the radio stack.
// Each service imports this package for the event structs it publishes or
// consumes. The JSON wire format is the contract between services.
package events

// PipelineMetadata is published by the sidecar when Liquidsoap's
// on_metadata handler fires during a track transition.
type PipelineMetadata struct {
	RID      string `json:"rid"`
	Artist   string `json:"artist"`
	Title    string `json:"title"`
	Album    string `json:"album"`
	Genre    string `json:"genre"`
	Filename string `json:"filename"`
}

// LiveSourceDetected is published when an SRT live source becomes active
// (after debounce in Liquidsoap).
type LiveSourceDetected struct {
	Source string `json:"source"`
}

// LiveSourceLost is published when an SRT live source goes silent.
type LiveSourceLost struct {
	Source string `json:"source"`
}

const (
	SubjectPipelineMetadata = "radio.pipeline.metadata"
	SubjectLiveDetected     = "radio.pipeline.live.detected"
	SubjectLiveLost         = "radio.pipeline.live.lost"
)
