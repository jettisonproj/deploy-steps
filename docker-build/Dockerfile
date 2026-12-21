# Build the docker-build binary
FROM golang:1.27.1 AS build
ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY

WORKDIR /workspace

COPY go.mod go.sum main.go ./

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
  CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
  go build -trimpath -ldflags="-s -w" -o docker-build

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

# Add the docker-build command to the buildkit image
FROM moby/buildkit:master-rootless
COPY --from=build /workspace/docker-build /home/user/docker-build
ENTRYPOINT ["/home/user/docker-build"]
