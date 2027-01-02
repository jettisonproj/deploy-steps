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

post-github-pr-comment() {
  local repo_short_name="$1"
  local pr_number="$2"
  local comment_data="$3"
  local gh_access_token="$4"

  # PR comments use the issues API. The pulls API is for comments on the diff
  curl \
    --silent \
    --show-error \
    --fail \
    --location \
    --header "Accept: application/vnd.github+json" \
    --header "Authorization: Bearer ${gh_access_token}" \
    --header "X-GitHub-Api-Version: 2022-11-28" \
    --data-binary "${comment_data}" \
    "https://api.github.com/repos/${repo_short_name}/issues/${pr_number}/comments"
}

post-gitea-pr-comment() {
  local gitea_base_url="$1"
  local repo_short_name="$2"
  local pr_number="$3"
  local comment_data="$4"
  local gitea_token="$5"

  # PR comments use the issues API, same as GitHub
  curl \
    --silent \
    --show-error \
    --fail \
    --location \
    --header "Accept: application/json" \
    --header "Authorization: token ${gitea_token}" \
    --header "Content-Type: application/json" \
    --data-binary "${comment_data}" \
    "${gitea_base_url}/api/v1/repos/${repo_short_name}/issues/${pr_number}/comments"
}
