#!/bin/bash
set -e
cd "$(dirname "$0")"

mkdir -p music

# Generate tagged MP3 files for the fallback playlist.
# Each track is 30 seconds — long enough that the 5-second crossfade
# doesn't consume the entire track, and metadata has time to propagate.
# Each uses a distinct frequency so spectral analysis can identify which
# source is playing at any point in the captured audio stream.
#
# Frequencies are widely separated to survive the audio processing chain
# (normalize + compress + limit) which generates harmonics from sine waves.
#   fallback-track-1.mp3: 300Hz, 30s  (low tone — pre-live track)
#   fallback-track-2.mp3: 1000Hz, 30s (mid tone — filler)
#   fallback-track-3.mp3: 2000Hz, 30s (high tone — post-live track)
#
# Live SRT source uses 5000Hz. The wide spacing (300, 1000, 2000, 5000)
# ensures bandpass filters can isolate each source even after compression.
FREQS=(0 300 1000 2000)
for i in 1 2 3; do
  freq=${FREQS[$i]}
  ffmpeg -y -f lavfi -i "sine=frequency=${freq}:duration=30" \
    -metadata artist="Fallback Artist ${i}" \
    -metadata title="Fallback Track ${i}" \
    -metadata album="Test Album" \
    -metadata genre="Electronic" \
    -b:a 128k \
    "music/fallback-track-${i}.mp3" 2>/dev/null
done

echo "Generated 3 fallback MP3 files (30s each) in testdata/music/"
