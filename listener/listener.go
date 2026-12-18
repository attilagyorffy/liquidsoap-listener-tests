// Package listener tests an audio stream from the outside: it plays the DJ by
// pushing tones over SRT, plays the listener by recording the public stream,
// and analyses the recording afterwards. All audio work is done by ffmpeg,
// which must be on PATH and built with SRT support.
package listener

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Process is a running ffmpeg.
type Process struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Stop ends ffmpeg and waits for it to exit. It is safe to call repeatedly.
func (p *Process) Stop() {
	p.cancel()
	<-p.done
}

func start(ctx context.Context, interrupt bool, args ...string) (*Process, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if interrupt {
		// Let ffmpeg finish the output file before it exits.
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 5 * time.Second
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	p := &Process{cancel: cancel, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// Record captures streamURL to outPath as mono 44.1 kHz PCM, for at most max.
// PCM avoids a second lossy encode, which would blur the spectrum.
func Record(ctx context.Context, streamURL, outPath string, max time.Duration) (*Process, error) {
	return start(ctx, true, "-nostdin", "-y",
		"-i", streamURL,
		"-acodec", "pcm_s16le", "-ar", "44100", "-ac", "1",
		"-t", strconv.FormatFloat(max.Seconds(), 'f', -1, 64), outPath,
	)
}

// StreamTone pushes a sine wave to an SRT listener in real time. Stop drops the
// connection abruptly, like a DJ losing their network.
func StreamTone(ctx context.Context, srtURL string, freqHz int) (*Process, error) {
	return stream(ctx, srtURL, fmt.Sprintf("sine=frequency=%d:sample_rate=44100", freqHz))
}

// StreamSilence pushes digital silence to an SRT listener in real time.
func StreamSilence(ctx context.Context, srtURL string) (*Process, error) {
	return stream(ctx, srtURL, "anullsrc=r=44100:cl=stereo")
}

func stream(ctx context.Context, srtURL, source string) (*Process, error) {
	return start(ctx, false, "-nostdin", "-re", "-f", "lavfi", "-i", source,
		"-c:a", "aac", "-b:a", "128k", "-f", "mpegts", srtURL)
}

// Region is a stretch of a recording, in seconds from its start.
type Region struct {
	Start    float64
	Duration float64
}

// DetectSilence returns every stretch of the recording quieter than -50 dB that
// lasts at least minDuration seconds.
func DetectSilence(file string, minDuration float64) ([]Region, error) {
	regions, _, err := analyse(file, fmt.Sprintf("silencedetect=noise=-50dB:d=%.1f", minDuration))
	return regions, err
}

// DetectBandSilence returns the stretches of the window in which freqHz was
// absent. Use it to ask "did the wanted source drop out?".
func DetectBandSilence(file string, freqHz int, startSec, endSec float64) ([]Region, error) {
	return bandSilence(file, freqHz, 80, -35, startSec, endSec)
}

// DetectBandPresence returns the stretches of the window in which freqHz was
// audible. Use it to ask "did an unwanted source leak?". ffmpeg detects silence
// but not presence, so this is the window minus its silences.
func DetectBandPresence(file string, freqHz int, startSec, endSec float64) ([]Region, error) {
	silences, err := bandSilence(file, freqHz, 60, -30, startSec, endSec)
	if err != nil {
		return nil, err
	}
	return complement(silences, startSec, endSec), nil
}

func bandSilence(file string, freqHz, widthHz, noiseDB int, startSec, endSec float64) ([]Region, error) {
	want := endSec - startSec
	if want <= 0 {
		return nil, fmt.Errorf("empty analysis window %.1f-%.1fs", startSec, endSec)
	}
	regions, got, err := analyse(file, fmt.Sprintf(
		"atrim=start=%.1f:duration=%.1f,asetpts=PTS-STARTPTS,bandpass=f=%d:width_type=h:w=%d,silencedetect=noise=%ddB:d=0.5",
		startSec, want, freqHz, widthHz, noiseDB))
	if err != nil {
		return nil, err
	}
	// Audio that was never recorded must not count as "no dropouts found".
	if got < want-0.5 {
		return nil, fmt.Errorf("recording covers %.1fs of the %.1fs window starting at %.1fs", got, want, startSec)
	}
	for i := range regions {
		regions[i].Start += startSec
	}
	return regions, nil
}

func complement(silences []Region, startSec, endSec float64) []Region {
	const tolerance = 0.5
	var presence []Region
	cursor := startSec
	for _, s := range silences {
		if s.Start > cursor+tolerance {
			presence = append(presence, Region{Start: cursor, Duration: s.Start - cursor})
		}
		cursor = s.Start + s.Duration
	}
	if cursor < endSec-tolerance {
		presence = append(presence, Region{Start: cursor, Duration: endSec - cursor})
	}
	return presence
}

// analyse runs an audio filter over file. It returns the silences that ffmpeg
// reported and how many seconds of audio came out of the filter.
func analyse(file, filter string) ([]Region, float64, error) {
	out, err := exec.Command("ffmpeg", "-nostdin", "-i", file, "-af", filter, "-f", "null", "-").CombinedOutput()
	if err != nil {
		return nil, 0, fmt.Errorf("ffmpeg %q on %s: %w\n%s", filter, file, err, out)
	}
	seconds, err := parseProcessed(string(out))
	if err != nil {
		return nil, 0, fmt.Errorf("ffmpeg %q on %s: %w", filter, file, err)
	}
	return parseSilenceDetect(string(out)), seconds, nil
}

var processedTime = regexp.MustCompile(`time=(\d+):(\d+):(\d+(?:\.\d+)?)`)

func parseProcessed(output string) (float64, error) {
	all := processedTime.FindAllStringSubmatch(output, -1)
	if len(all) == 0 {
		return 0, fmt.Errorf("no audio was processed")
	}
	last := all[len(all)-1]
	h, _ := strconv.ParseFloat(last[1], 64)
	m, _ := strconv.ParseFloat(last[2], 64)
	s, _ := strconv.ParseFloat(last[3], 64)
	return h*3600 + m*60 + s, nil
}

func parseSilenceDetect(output string) []Region {
	var regions []Region
	var start float64
	for _, line := range strings.Split(output, "\n") {
		if _, rest, ok := strings.Cut(line, "silence_start: "); ok {
			start = firstFloat(rest)
		}
		if _, rest, ok := strings.Cut(line, "silence_duration: "); ok {
			regions = append(regions, Region{Start: start, Duration: firstFloat(rest)})
		}
	}
	return regions
}

func firstFloat(s string) float64 {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(fields[0], 64)
	return v
}
