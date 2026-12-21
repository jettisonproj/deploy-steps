# Build the github-check binary
FROM golang:1.27.1 AS build
ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY

WORKDIR /workspace

COPY go.mod go.sum main.go ./

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
  go build -trimpath -ldflags="-s -w" -o github-check

# Lint. Tests are skipped for deploy steps
# Instead, they should be covered by the caller
FROM build AS test-results
ARG GOPROXY
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  gofmt -d -e -s . && \
  go vet ./... && \
  go tool staticcheck ./... && \
  go fix -diff ./...

# Skip the integration test for deploy steps
FROM scratch AS integration-test

# Build the image for the deploy step
FROM scratch
# Add the CA certificates needed for the GitHub API
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /workspace/github-check /github-check
# Create /tmp, which is used for the check run id output file
WORKDIR /tmp
ENTRYPOINT ["/github-check"]
