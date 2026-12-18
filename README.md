# Liquidsoap listener tests

End-to-end tests for an internet radio that check what a listener hears, not what the system reports.

The tests start a real radio, play the DJ, record the public stream as one WAV file, and analyse the recording afterwards. Each source plays a different sine tone, so a band-pass filter shows which source was on air at any moment.

This is the code and the slide deck from the talk "End-to-End Testing Radio Pipelines" at Liquidshop 6 (May 2026). The background is in the post [Do you know what's actually on air?](https://attilagyorffy.com/blog/do-you-know-whats-actually-on-air/)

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

## Known failures

On an Apple silicon Mac with OrbStack, two of the seven broadcast tests fail. They fail with Liquidsoap v2.4.2 and v2.4.4. They have not been run on other machines from this repository.

- `TestFullBroadcastLifecycle`: during the live session, Liquidsoap logs `Buffer emptied` for the live input and inserts silence. The live tone then has gaps of about five seconds, and the end of the live audio reaches the listener more than 25 seconds after the DJ disconnects. The checks for the track after the live session fail.
- `TestAntiFlapping`: four connections of half a second each produce one "live" event. The test expects none.

To try another Liquidsoap version, set `LIQUIDSOAP_VERSION=v2.4.2 make test`.

## Licence

[MIT](LICENSE)
