package listener

import (
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

// fixture is 4s of 300 Hz, then 5s of 5000 Hz, then 3s of digital silence.
// The unequal lengths make a wrong offset or a swapped band visible.
func fixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Fatal("ffmpeg is required")
	}
	file := filepath.Join(t.TempDir(), "fixture.wav")
	out, err := exec.Command("ffmpeg", "-nostdin", "-y",
		"-f", "lavfi", "-i", "sine=frequency=300:sample_rate=44100:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=5000:sample_rate=44100:duration=5",
		"-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=3",
		"-filter_complex", "[0][1][2]concat=n=3:v=0:a=1,volume=12dB", file).CombinedOutput()
	if err != nil {
		t.Fatalf("create fixture: %v\n%s", err, out)
	}
	return file
}

func assertRegions(t *testing.T, got []Region, err error, want ...Region) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if math.Abs(got[i].Start-want[i].Start) > 0.2 || math.Abs(got[i].Duration-want[i].Duration) > 0.2 {
			t.Errorf("region %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestDetectSilence(t *testing.T) {
	file := fixture(t)
	got, err := DetectSilence(file, 2)
	assertRegions(t, got, err, Region{9, 3})
	got, err = DetectSilence(file, 3.5)
	assertRegions(t, got, err)
}

func TestDetectBandSilence(t *testing.T) {
	file := fixture(t)
	got, err := DetectBandSilence(file, 5000, 1, 11)
	assertRegions(t, got, err, Region{1, 3}, Region{9, 2})
	got, err = DetectBandSilence(file, 5000, 5, 8)
	assertRegions(t, got, err)
}

func TestDetectBandPresence(t *testing.T) {
	file := fixture(t)
	got, err := DetectBandPresence(file, 5000, 1, 11)
	assertRegions(t, got, err, Region{4, 5})
	got, err = DetectBandPresence(file, 300, 5, 8)
	assertRegions(t, got, err)
}

func TestAnalysisRejectsMissingAudio(t *testing.T) {
	file := fixture(t)
	if _, err := DetectBandSilence(file, 5000, 5, 60); err == nil {
		t.Error("window past the end of the recording: want an error")
	}
	if _, err := DetectBandSilence(file, 5000, 8, 5); err == nil {
		t.Error("reversed window: want an error")
	}
	if _, err := DetectSilence(filepath.Join(t.TempDir(), "missing.wav"), 1); err == nil {
		t.Error("missing recording: want an error")
	}
}
