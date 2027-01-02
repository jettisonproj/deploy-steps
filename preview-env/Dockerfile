# Build the image for the deploy step
FROM ubuntu:24.04 AS build
# Optional kubectl release url, e.g. a mirror of https://dl.k8s.io/release
ARG KUBECTL_RELEASE_URL=https://dl.k8s.io/release
RUN apt-get update && \
  apt-get -y install curl git jq yq python3-minimal python3-yaml && \
  apt-get clean && \
  rm -rf /var/lib/apt/lists /var/cache/apt/archives && \
  curl -LsSfO "${KUBECTL_RELEASE_URL}/$(curl -LsSf "${KUBECTL_RELEASE_URL}/stable.txt")/bin/linux/amd64/kubectl" && \
  chmod +x ./kubectl && \
  mv kubectl /usr/local/bin

WORKDIR /root

COPY log.sh wait-for-resource.sh generate-github-installation-access-token.sh post-pr-comment.sh add-preview-environment-tags.py deploy-step-preview-env.sh .
COPY preview_env_tags ./preview_env_tags

CMD ["./deploy-step-preview-env.sh"]

# Run the unit tests
FROM build AS test-results
COPY tests ./tests
RUN python3 tests/run-e2e-tests.py

# Skip integration test for deploy steps
# Instead, it should be covered by the caller
FROM scratch AS integration-test

# For the final layer, use the build stage to exclude tests
FROM build
