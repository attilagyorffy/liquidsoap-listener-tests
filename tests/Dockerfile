# The test runner plays both the DJ and the listener, so it needs the compiled
# Go tests and an ffmpeg with SRT support.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pipeline/events/ pipeline/events/
COPY listener/ listener/
COPY tests/ tests/
RUN CGO_ENABLED=0 go test -c -o /broadcast-tests ./tests

FROM linuxserver/ffmpeg:latest
COPY --from=build /broadcast-tests /broadcast-tests
ENTRYPOINT ["/broadcast-tests", "-test.v", "-test.timeout", "10m"]
