# Skip test for deploy steps
# Instead, it should be covered by the caller
FROM scratch AS test-results
FROM scratch AS integration-test

# Build the image for the deploy step
FROM ubuntu:24.04
# Optional kubectl release url, e.g. a mirror of https://dl.k8s.io/release
ARG KUBECTL_RELEASE_URL=https://dl.k8s.io/release
RUN apt-get update && \
  apt-get -y install curl git jq yq && \
  apt-get clean && \
  rm -rf /var/lib/apt/lists /var/cache/apt/archives && \
  curl -LsSfO "${KUBECTL_RELEASE_URL}/$(curl -LsSf "${KUBECTL_RELEASE_URL}/stable.txt")/bin/linux/amd64/kubectl" && \
  chmod +x ./kubectl && \
  mv kubectl /usr/local/bin

WORKDIR /root

COPY log.sh generate-github-installation-access-token.sh wait-for-resource.sh git-push.sh deploy-step-argocd.sh .

CMD ["./deploy-step-argocd.sh"]
