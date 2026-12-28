# Build context: apps/orbit-portal/
#   docker build --build-arg VERSION=$(git rev-parse --short HEAD) -t orbit-portal:local apps/orbit-portal

# node:26.15.1-trixie-slim (multi-arch index digest); the version in web/.nvmrc
FROM node:26.15.1-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS web

WORKDIR /src

# Dependencies are a cached layer, rebuilt only when the lock file changes.
# No dependency needs its install script on Linux.
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --ignore-scripts --no-audit --no-fund

COPY web/ ./
RUN npm run build

# golang:1.27.5 (multi-arch index digest)
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build

WORKDIR /src

# Module downloads are a cached layer, rebuilt only when dependencies change.
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./

ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/orbit-portal .

# gcr.io/distroless/static-debian13:nonroot (multi-arch index digest)
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/azizmabrouki/orbit" \
      org.opencontainers.image.revision="${VERSION}" \
      org.opencontainers.image.title="orbit-portal" \
      org.opencontainers.image.description="Orbit developer portal"

COPY --from=build /out/orbit-portal /orbit-portal
COPY --from=web /src/dist /web

# The built frontend. The bind address stays 127.0.0.1 unless BIND_ADDRESS
# is set (the cluster sets it in orbit.yaml); ORBIT_REPO_DIR comes from the
# chart's gitSync opt-in.
ENV WEB_DIR=/web

# Numeric, so Kubernetes can enforce runAsNonRoot without a name lookup.
USER 65532:65532
EXPOSE 8080 9090
# Exec form: the binary is PID 1 and receives SIGTERM directly.
ENTRYPOINT ["/orbit-portal"]
