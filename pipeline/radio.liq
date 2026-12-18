#!/usr/bin/liquidsoap

# ============================================================
# The radio under test: live DJs, scheduled queue, fallback playlist.
#
# This is a real station's script with shorter timings, so that the
# tests finish sooner:
# - live debounce: 2 polls @ 1s = 2s (station: 3 polls @ 2s = 6s)
# - blank.strip max_blank: 5s (station: 30s)
# ============================================================

# --- Telnet server ---
settings.server.telnet := true
settings.server.telnet.bind_addr := "0.0.0.0"
settings.server.telnet.port := 1234

# --- Prometheus ---
settings.prometheus.server := true
settings.prometheus.server.port := 9599

# --- Custom Prometheus metrics ---
source_is_ready = prometheus.gauge(
  help="Whether the music source has tracks available",
  labels=["source"],
  "source_is_ready"
)

source_is_playing = prometheus.gauge(
  help="Which source is currently on air (1=active)",
  labels=["source"],
  "source_is_playing"
)

# --- Sources ---

# Emergency fallback: sine wave tone (always available)
emergency = sine(440.0)
emergency = amplify(0.15, emergency)

# --- Live SRT inputs ---
def notify_live_state(source_name, active)
  live_url = string.concat([
    environment.get(default="http://localhost:8080", "SIDECAR_URL"),
    "/live"
  ])
  body = string.concat([
    '{"source":"', source_name, '","active":', (if active then "true" else "false" end), '}'
  ])
  ignore(http.post(
    data=body,
    headers=[("Content-Type", "application/json")],
    timeout=5.0,
    live_url
  ))
end

live_1_raw = input.ffmpeg(id="live_1",
  self_sync=true,
  max_buffer=10.0,
  string.concat(["srt://0.0.0.0:9000?mode=listener&pkt_size=1316&passphrase=", environment.get("SRT_PASSPHRASE")])
)
live_1_buf = buffer(id="live_1_buf", buffer=0.5, max=10.0, live_1_raw)
live_1_safe = fallback(id="live_1_safe", track_sensitive=false, [live_1_buf, blank(id="live_1_blank")])
live_1_merged = merge_tracks(live_1_safe)
# TEST: shorter max_blank (5s vs 30s production) for faster blank detection tests
live_1 = blank.strip(id="live_1_strip", max_blank=5.0, threshold=-70.0, live_1_merged)

live_2_raw = input.ffmpeg(id="live_2",
  self_sync=true,
  max_buffer=10.0,
  string.concat(["srt://0.0.0.0:9001?mode=listener&pkt_size=1316&passphrase=", environment.get("SRT_PASSPHRASE")])
)
live_2_buf = buffer(id="live_2_buf", buffer=0.5, max=10.0, live_2_raw)
live_2_safe = fallback(id="live_2_safe", track_sensitive=false, [live_2_buf, blank(id="live_2_blank")])
live_2_merged = merge_tracks(live_2_safe)
live_2 = blank.strip(id="live_2_strip", max_blank=5.0, threshold=-70.0, live_2_merged)

# --- Live state detection ---
# TEST: shorter debounce (2 polls @ 1s = 2s, vs 3 @ 2s = 6s production)
live_1_reported = ref(false)
live_2_reported = ref(false)
live_1_stable_count = ref(0)
live_2_stable_count = ref(0)

let debounce_threshold = 2

thread.run(every=1.0, {
  # Check live_1
  let is_ready_1 = live_1.is_ready()
  if is_ready_1 then
    if not live_1_reported() then
      live_1_stable_count := live_1_stable_count() + 1
      if live_1_stable_count() >= debounce_threshold then
        live_1_reported := true
        live_1_stable_count := 0
        notify_live_state("live_1", true)
      end
    else
      live_1_stable_count := 0
    end
  else
    if live_1_reported() then
      live_1_stable_count := live_1_stable_count() + 1
      if live_1_stable_count() >= debounce_threshold then
        live_1_reported := false
        live_1_stable_count := 0
        notify_live_state("live_1", false)
      end
    else
      live_1_stable_count := 0
    end
  end

  # Check live_2
  let is_ready_2 = live_2.is_ready()
  if is_ready_2 then
    if not live_2_reported() then
      live_2_stable_count := live_2_stable_count() + 1
      if live_2_stable_count() >= debounce_threshold then
        live_2_reported := true
        live_2_stable_count := 0
        notify_live_state("live_2", true)
      end
    else
      live_2_stable_count := 0
    end
  else
    if live_2_reported() then
      live_2_stable_count := live_2_stable_count() + 1
      if live_2_stable_count() >= debounce_threshold then
        live_2_reported := false
        live_2_stable_count := 0
        notify_live_state("live_2", false)
      end
    else
      live_2_stable_count := 0
    end
  end
})

# Managed queue — tracks pushed via telnet
queue = request.queue(id="queue")

# Fallback playlist — plays if queue is empty (safety net)
music = playlist(
  "/external/music",
  mode="randomize",
  reload_mode="rounds",
  reload=1
)

# Source chain: live → queue → playlist fallback → emergency
radio = fallback(
  track_sensitive=false,
  [live_1, live_2, queue, music, emergency]
)

# --- Audio processing ---
radio = normalize(radio)

radio = compress(
  radio,
  threshold=-14.0,
  ratio=3.0,
  attack=10.0,
  release=200.0,
  gain=3.0
)

radio = limit(radio, threshold=-1.0, attack=5.0, release=50.0)

# --- Crossfade ---
radio = crossfade(duration=5.0, radio)

# Safety net — make the source infallible
radio = mksafe(radio)

# --- Prometheus latency monitoring ---
latency_monitor = prometheus.latency(labels=["source"])
latency_monitor(label_values=["main"], radio)

# --- Prometheus source tracking ---
thread.run(every=5.0, {
  let set_queue = source_is_ready(label_values=["queue"])
  set_queue(if queue.is_ready() then 1.0 else 0.0 end)

  let set_ready = source_is_ready(label_values=["music"])
  set_ready(if music.is_ready() then 1.0 else 0.0 end)

  let set_emergency = source_is_ready(label_values=["emergency"])
  set_emergency(1.0)

  let set_live_1 = source_is_ready(label_values=["live_1"])
  set_live_1(if live_1_raw.is_ready() then 1.0 else 0.0 end)

  let set_live_2 = source_is_ready(label_values=["live_2"])
  set_live_2(if live_2_raw.is_ready() then 1.0 else 0.0 end)
})

# --- Metadata logging + sidecar webhook ---
def notify_sidecar(m)
  log(string.concat(["Now playing: ", m["artist"], " - ", m["title"]]))
  body = string.concat([
    '{"rid":', json.stringify(m["rid"]),
    ',"artist":', json.stringify(m["artist"]),
    ',"title":', json.stringify(m["title"]),
    ',"album":', json.stringify(m["album"]),
    ',"genre":', json.stringify(m["genre"]),
    ',"filename":', json.stringify(m["filename"]),
    '}'
  ])
  sidecar_url = string.concat([
    environment.get(default="http://localhost:8080", "SIDECAR_URL"),
    "/metadata"
  ])
  ignore(http.post(
    data=body,
    headers=[("Content-Type", "application/json")],
    timeout=5.0,
    sidecar_url
  ))
end

radio.on_metadata(synchronous=false, notify_sidecar)

# --- Web UIs (served on Harbor port) ---
interactive.harbor(port=8010)
server.harbor(port=8010)

# --- Outputs ---

aac_hifi = %ffmpeg(
  format="mpegts",
  %audio(codec="aac", channels=2, ar=44100, b="192k")
)

output.harbor.hls(
  port=8010,
  path="/hls",
  playlist="live.m3u8",
  segment_duration=2.0,
  segments=3,
  segments_overhead=2,
  [("aac_hifi", aac_hifi)],
  mksafe(buffer(id="hls_buffer", buffer=2.0, max=10.0, radio))
)

# Icecast output — what listeners connect to
output.icecast(
  %mp3(bitrate=192),
  host="icecast",
  port=8000,
  password=environment.get("ICECAST_SOURCE_PASSWORD"),
  mount="/stream.mp3",
  name="Test Radio",
  description="Radio under test",
  genre="Electronic",
  url="https://test.local",
  radio
)
