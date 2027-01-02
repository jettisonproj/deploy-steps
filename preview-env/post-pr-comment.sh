#!/bin/bash
#
# Exposes functions to post a comment with the preview url on a PR
#
set -o errexit
set -o nounset
set -o pipefail


#
# Create the request body for the comment. GitHub and Gitea take the same fields
#
create-comment-data() {
  local preview_url="$1"
  local revision="$2"

  jq --null-input \
    --arg body "Preview environment for \`${revision:0:7}\` is ready: ${preview_url}" \
    '{body: $body}'
}
