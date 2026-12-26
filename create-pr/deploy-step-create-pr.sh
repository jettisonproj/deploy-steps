#!/bin/bash
#
# Create a new pr in a specified repo after substituting a string
# with a new value
#
set -o errexit
set -o nounset
set -o pipefail


cd "$(dirname "${0}")"
source ./log.sh
source ./generate-github-installation-access-token.sh
source ./git-push-to-branch.sh


usage() {
  echo "$0 <subcommand> [OPTIONS]"
  echo
  echo "Subcommands:"
  echo "  github - Create a PR on GitHub"
  echo "  gitea  - Create a PR on Gitea"
  echo
  echo "github options:"
  echo "  --repo-url               - url of the git repo to clone"
  echo "  --repo-short-name        - repo short name. e.g. <repo-org>/<repo-name>"
  echo "  --repo-branch            - branch of the git repo to clone"
  echo "  --app-id                 - github app id"
  echo "  --app-user-id            - github app user id"
  echo "  --app-user-name          - github app user name"
  echo "  --key-path               - path to the private key of the github app"
  echo "  --file-paths             - file path to apply the substituion to"
  echo "  --image-registry         - the registry of the image. will be used as a prefix of the full image name"
  echo "  --image-repo-prefix      - the image repository prefix"
  echo "  --image-tag              - the image tag"
  echo "  --image-repo-suffix      - the image repository suffix"
  echo "  --created-pr-number-file - the path to write the created pr number to"
  echo
  echo "gitea options:"
  echo "  --repo-url               - url of the git repo to clone"
  echo "  --repo-short-name        - repo short name. e.g. <repo-org>/<repo-name>"
  echo "  --repo-branch            - branch of the git repo to clone"
  echo "  --gitea-base-url         - the gitea base url. e.g. http://gitea:3000"
  echo "  --config-path            - path to the config.json of the gitea user, with its username, email and token"
  echo "  --user-name              - the user name of the gitea user, which owns the token"
  echo "  --user-email             - the email of the gitea user, used for its commits"
  echo "  --file-paths             - file path to apply the substituion to"
  echo "  --image-registry         - the registry of the image. will be used as a prefix of the full image name"
  echo "  --image-repo-prefix      - the image repository prefix"
  echo "  --image-tag              - the image tag"
  echo "  --image-repo-suffix      - the image repository suffix"
  echo "  --created-pr-number-file - the path to write the created pr number to"

  exit 1
}

main() {
  if [[ "$#" == 0 ]]; then
    usage
  fi

  subcommand="$1"
  shift

  case "${subcommand}" in
    github)
      create-github-pr "$@"
      ;;
    gitea)
      create-gitea-pr "$@"
      ;;
    *)
      echo "Unknown subcommand: ${subcommand}"
      usage
      ;;
  esac
}

create-github-pr() {
  # Parse Arguments
  while [[ "$#" -gt 0 ]]; do
    case "$1" in
      --repo-url)
        repo_url="${2}"
        shift
        shift
        ;;
      --repo-short-name)
        repo_short_name="${2}"
        shift
        shift
        ;;
      --repo-branch)
        repo_branch="${2}"
        shift
        shift
        ;;
      --app-id)
        app_id="${2}"
        shift
        shift
        ;;
      --app-user-id)
        app_user_id="${2}"
        shift
        shift
        ;;
      --app-user-name)
        app_user_name="${2}"
        shift
        shift
        ;;
      --key-path)
        key_path="${2}"
        shift
        shift
        ;;
      --file-paths)
        file_paths="${2}"
        shift
        shift
        ;;
      --image-registry)
        image_registry="${2}"
        shift
        shift
        ;;
      --image-repo-prefix)
        image_repo_prefix="${2}"
        shift
        shift
        ;;
      --image-tag)
        image_tag="${2}"
        shift
        shift
        ;;
      --image-repo-suffix)
        image_repo_suffix="${2}"
        shift
        shift
        ;;
      --created-pr-number-file)
        created_pr_number_file="${2}"
        shift
        shift
        ;;
      *)
        echo "Unknown option: $1"
        usage
        ;;
    esac
  done

  debug "Creating GitHub PR with parameters:"
  debug "  repo_url=${repo_url}"
  debug "  repo_short_name=${repo_short_name}"
  debug "  repo_branch=${repo_branch}"
  debug "  app_id=${app_id}"
  debug "  app_user_id=${app_user_id}"
  debug "  app_user_name=${app_user_name}"
  debug "  key_path=${key_path}"
  debug "  file_paths=${file_paths}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  created_pr_number_file=${created_pr_number_file}"

  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  pr_branch="${image_repo_prefix}${image_repo_suffix}-${image_tag}"
  debug "Derived parameters:"
  debug "  full_image_name=${full_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Configure git
  info "Configuring git"
  git config user.name "${app_user_name}"
  git config user.email "${app_user_id}+${app_user_name}@users.noreply.github.com"
  gh_access_token="$(generate-installation-access-token "${app_id}" "${key_path}" "${image_repo_prefix}")"
  git config user.password "${gh_access_token}"

  # Perform the subtitution
  for file_path in ${file_paths}; do
    info "Substituting image version for: ${file_path}"
    if [[ -d "${file_path}" ]]; then
      sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${file_path}"/*
    else
      sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${file_path}"
    fi
  done

  # Commit to git
  info "Pushing to git"
  if git diff --quiet; then
    warn "No changes to commit"
    warn "Exiting early"
    echo 0 > "${created_pr_number_file}"
    exit 0
  fi

  pr_title="Bump \`${image_repo_prefix}${image_repo_suffix}\` to \`${image_tag:0:8}\`"
  pr_body="Bump \`${image_repo_prefix}${image_repo_suffix}\` to version:
  [\`${image_tag}\`](https://github.com/${image_repo_prefix}/commit/${image_tag})"

  git commit -am "${pr_title}

  ${pr_body}"

  # Push to a branch
  new_repo_url="${repo_url/github.com/${app_user_name}:${gh_access_token}@github.com}"
  git remote set-url origin "${new_repo_url}"
  git-push-to-branch "${repo_branch}" "${pr_branch}"

  # Create a PR
  pull_request_data="$(
    jq --null-input \
      --arg title "${pr_title}" \
      --arg body "${pr_body}" \
      --arg head "${pr_branch}" \
      --arg base "${repo_branch}" \
      '{title: $title, body: $body, head: $head, base: $base}'
  )"

  create_pr_response="$(
    curl \
    --silent \
    --show-error \
    --fail \
    --location \
    --header "Accept: application/vnd.github+json" \
    --header "Authorization: Bearer ${gh_access_token}" \
    --header "X-GitHub-Api-Version: 2022-11-28" \
    --data-binary "${pull_request_data}"  \
    "https://api.github.com/repos/${repo_short_name}/pulls"
  )"

  info "Created PR with response: ${create_pr_response}"

  echo "${create_pr_response}" | jq -re '.number' > "${created_pr_number_file}"
}

create-gitea-pr() {
  # Parse Arguments
  while [[ "$#" -gt 0 ]]; do
    case "$1" in
      --repo-url)
        repo_url="${2}"
        shift
        shift
        ;;
      --repo-short-name)
        repo_short_name="${2}"
        shift
        shift
        ;;
      --repo-branch)
        repo_branch="${2}"
        shift
        shift
        ;;
      --gitea-base-url)
        gitea_base_url="${2%/}"
        shift
        shift
        ;;
      --config-path)
        config_path="${2}"
        shift
        shift
        ;;
      --file-paths)
        file_paths="${2}"
        shift
        shift
        ;;
      --image-registry)
        image_registry="${2}"
        shift
        shift
        ;;
      --image-repo-prefix)
        image_repo_prefix="${2}"
        shift
        shift
        ;;
      --image-tag)
        image_tag="${2}"
        shift
        shift
        ;;
      --image-repo-suffix)
        image_repo_suffix="${2}"
        shift
        shift
        ;;
      --created-pr-number-file)
        created_pr_number_file="${2}"
        shift
        shift
        ;;
      *)
        echo "Unknown option: $1"
        usage
        ;;
    esac
  done

  debug "Creating Gitea PR with parameters:"
  debug "  repo_url=${repo_url}"
  debug "  repo_short_name=${repo_short_name}"
  debug "  repo_branch=${repo_branch}"
  debug "  gitea_base_url=${gitea_base_url}"
  debug "  config_path=${config_path}"
  debug "  file_paths=${file_paths}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  created_pr_number_file=${created_pr_number_file}"

  user_name="$(jq -re '.username' "${config_path}")"
  user_email="$(jq -re '.email' "${config_path}")"
  gitea_token="$(jq -re '.token' "${config_path}")"
  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  pr_branch="${image_repo_prefix}${image_repo_suffix}-${image_tag}"
  debug "Derived parameters:"
  debug "  user_name=${user_name}"
  debug "  user_email=${user_email}"
  debug "  gitea_token=***"
  debug "  full_image_name=${full_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Configure git
  info "Configuring git"
  git config user.name "${user_name}"
  git config user.email "${user_email}"
  gitea_token="$(cat "${token_path}")"

  # Perform the subtitution
  for file_path in ${file_paths}; do
    info "Substituting image version for: ${file_path}"
    if [[ -d "${file_path}" ]]; then
      sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${file_path}"/*
    else
      sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${file_path}"
    fi
  done

  # Commit to git
  info "Pushing to git"
  if git diff --quiet; then
    warn "No changes to commit"
    warn "Exiting early"
    echo 0 > "${created_pr_number_file}"
    exit 0
  fi

  pr_title="Bump \`${image_repo_prefix}${image_repo_suffix}\` to \`${image_tag:0:8}\`"
  pr_body="Bump \`${image_repo_prefix}${image_repo_suffix}\` to version:
  [\`${image_tag}\`](${gitea_base_url}/${image_repo_prefix}/commit/${image_tag})"

  git commit -am "${pr_title}

  ${pr_body}"

  # Push to a branch. The credentials are added after the url scheme, e.g.
  # http://gitea:3000/org/repo.git -> http://<user>:<token>@gitea:3000/org/repo.git
  new_repo_url="${repo_url/:\/\//://${user_name}:${gitea_token}@}"
  git remote set-url origin "${new_repo_url}"
  git-push-to-branch "${repo_branch}" "${pr_branch}"

  # Create a PR. The Gitea API takes the same fields as GitHub
  pull_request_data="$(
    jq --null-input \
      --arg title "${pr_title}" \
      --arg body "${pr_body}" \
      --arg head "${pr_branch}" \
      --arg base "${repo_branch}" \
      '{title: $title, body: $body, head: $head, base: $base}'
  )"

  create_pr_response="$(
    curl \
    --silent \
    --show-error \
    --fail \
    --location \
    --header "Accept: application/json" \
    --header "Authorization: token ${gitea_token}" \
    --header "Content-Type: application/json" \
    --data-binary "${pull_request_data}"  \
    "${gitea_base_url}/api/v1/repos/${repo_short_name}/pulls"
  )"

  info "Created PR with response: ${create_pr_response}"

  echo "${create_pr_response}" | jq -re '.number' > "${created_pr_number_file}"
}

main "$@"
