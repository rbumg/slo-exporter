# Build stage.
FROM golang:1.24-alpine AS build
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum ./
RUN go mod download

# Build a static binary.
COPY . .
RUN CGO_ENABLED=0 GOFLAGS=-trimpath go build \
    -ldflags="-s -w" \
    -o /out/slo-exporter ./cmd/slo-exporter

# Runtime stage: distroless, non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/slo-exporter /usr/local/bin/slo-exporter

EXPOSE 9888
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/slo-exporter"]
