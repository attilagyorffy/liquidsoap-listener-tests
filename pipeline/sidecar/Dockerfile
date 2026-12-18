FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY pipeline/ pipeline/
RUN CGO_ENABLED=0 go build -o /sidecar ./pipeline/sidecar

FROM alpine:3
COPY --from=build /sidecar /sidecar
ENTRYPOINT ["/sidecar"]
