# Build context: apps/orbit-demo/
#   docker build --build-arg VERSION=$(git rev-parse --short HEAD) -t orbit-demo:local apps/orbit-demo

# golang:1.27.3 (multi-arch index digest)
FROM golang:1.27.3@sha256:e519d3b0a5b285e5aa53ab9eef02bc6bbb9cb04608389b743a136a9ce75f0d1e AS build

WORKDIR /src

# Module downloads are a cached layer, rebuilt only when dependencies change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/orbit-demo .

# gcr.io/distroless/static-debian13:nonroot (multi-arch index digest)
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/azizmabrouki/orbit" \
      org.opencontainers.image.revision="${VERSION}" \
      org.opencontainers.image.title="orbit-demo" \
      org.opencontainers.image.description="Orbit sample workload"

COPY --from=build /out/orbit-demo /orbit-demo

# Numeric, so Kubernetes can enforce runAsNonRoot without a name lookup.
USER 65532:65532
EXPOSE 8080 9090
# Exec form: the binary is PID 1 and receives SIGTERM directly.
ENTRYPOINT ["/orbit-demo"]
