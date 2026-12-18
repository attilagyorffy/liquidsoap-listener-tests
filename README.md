# Liquidsoap listener tests

End-to-end tests for an internet radio that check what a listener hears, not what the system reports.

The tests start a real radio, play the DJ, record the public stream as one WAV file, and analyse the recording afterwards. Each source plays a different sine tone, so a band-pass filter shows which source was on air at any moment.

This is the code and the slide deck from my talk "End-to-End Testing Radio Pipelines" at Liquidshop 6 (May 2026). You can [watch the recording on YouTube](https://www.youtube.com/watch?v=tS6PphzGams). The background is in my post [Do you know what's actually on air?](https://attilagyorffy.com/blog/do-you-know-whats-actually-on-air/)

## Contents

| Directory | What it holds |
|---|---|
| `listener/` | The testing framework: a small Go package that sends tones over SRT, records a stream and finds silence, dropouts and leaks. It does not depend on the radio. |
| `pipeline/` | The radio under test: the Liquidsoap script, the Icecast configuration, and a Go sidecar that turns Liquidsoap webhooks into NATS events. |
| `tests/` | The broadcast tests that use the framework against the pipeline. |
| `slides/` | The slide deck as PDF, with its [Marp](https://marp.app) source and images. |

## Run the tests

You need Docker, `make` and ffmpeg.

```sh
make test
```

This starts the radio, runs all tests and removes the containers. It takes about five minutes after the first image build. The recording stays in `captures/full-lifecycle.wav`, so you can listen to it.

To test only the framework and the sidecar, which takes seconds and needs Go and ffmpeg but not Docker:

```sh
make unit
```

## Use the framework on your own stream

```go
rec, err := listener.Record(ctx, "http://localhost:8000/stream.mp3", "out.wav", time.Minute)
// ... run your scenario ...
rec.Stop()

// When was the 5000 Hz source missing between 20s and 50s?
dropouts, err := listener.DetectBandSilence("out.wav", 5000, 20, 50)

// When was the 300 Hz source audible, although it should not be?
leaks, err := listener.DetectBandPresence("out.wav", 300, 20, 50)
```

The analysis returns an error if the recording does not cover the window. Missing audio never counts as "no problems found".

Choose tones that are far apart. Compressors and crossfades create new frequencies from the tones you send, and those must not land on another tone.

## Two bugs these tests found

The pipeline from the talk had two faults that its webhooks and events did not show. Both are fixed here, so `pipeline/radio.liq` differs from the talk in two ways.

**Gaps in the live audio.** The script applied `crossfade` to everything, including the DJ. `crossfade` reads five seconds ahead, but a live source has no audio from the future. It drained the live buffer, Liquidsoap filled the hole with silence, and the listener heard gaps of about five seconds. Now only the automated tracks crossfade. The change to and from a DJ is a direct cut, not the crossfade that the slides show.

**A half-second connection took over the station.** The script asked whether the live source was ready. After a short connection, the inserted silence kept it ready for five more seconds, so the radio announced a DJ and played silence. Now a DJ goes on air only after audio has arrived for two checks in a row, one second apart.

The original tests allowed short dropouts as "crossfade artifacts", which hid part of the first fault. The checks for the live tone now allow none.

When a DJ disconnects, the listener still hears about five seconds of silence. This is intended: it gives the DJ time to reconnect. Change `max_blank` in `pipeline/radio.liq` to adjust it.

To test another Liquidsoap version, run `LIQUIDSOAP_VERSION=v2.4.2 make test`.

## Licence

[MIT](LICENSE)
