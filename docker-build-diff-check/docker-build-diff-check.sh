#!/bin/bash
#
# Clone the specified commit to prepare for a docker build
#
# Additionally:
# - Adds a status file with "Skipped" if no relevant files changed
# - Adds override files to the clone directory after cloning
#
set -o errexit
set -o nounset
set -o pipefail


cd "$(dirname "${0}")"
source ./log.sh


usage() {
  echo "$0 [OPTIONS]"
  echo
  echo "OPTIONS:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --clone-path           - the path to clone the repo to"
  echo "  --head-revision-hash   - the head revision id (e.g. commit sha hash)"
  echo "  --head-revision-ref    - the head ref that will be used locally"
  echo "  --dockerfile           - the path to the dockerfile to build"
  echo "  --docker-context-dir   - the path to the docker context used for the build"
  echo "  --status-file          - the path to write the status to. The value is set to Skipped"
  echo "                         - if no image build was performed and can be accessed if the"
  echo "                         - execution was successful"
  echo "  --repo-override-dir    - After cloning, add the override files from this directory"
  echo "                         - to the clone directory"
  echo "  --base-revision-hash   - if non-empty, the base ref revision id (e.g. commit sha hash)"
  echo "  --base-revision-ref    - if non-empty, the base ref that will be used locally"

  exit 1
}

main() {
  # Parse Arguments
  while [[ "$#" -gt 0 ]]; do
    case "$1" in
      --repo-url)
        repo_url="${2}"
        shift
        shift
        ;;
      --clone-path)
        clone_path="${2}"
        shift
        shift
        ;;
      --head-revision-hash)
        head_revision_hash="${2}"
        shift
        shift
        ;;
      --head-revision-ref)
        head_revision_ref="${2}"
        shift
        shift
        ;;
      --dockerfile)
        dockerfile="${2}"
        shift
        shift
        ;;
      --docker-context-dir)
        docker_context_dir="${2}"
        shift
        shift
        ;;
      --status-file)
        status_file="${2}"
        shift
        shift
        ;;
      --repo-override-dir)
        repo_override_dir="${2}"
        shift
        shift
        ;;
      --base-revision-hash)
        base_revision_hash="${2}"
        shift
        shift
        ;;
      --base-revision-ref)
        base_revision_ref="${2}"
        shift
        shift
        ;;
      *)
        echo "Unknown option: $1"
        usage
        ;;
    esac
  done

  debug "$0 with parameters:"
  debug "- repo_url=${repo_url}"
  debug "- clone_path=${clone_path}"
  debug "- head_revision_hash=${head_revision_hash}"
  debug "- head_revision_ref=${head_revision_ref}"
  debug "- dockerfile=${dockerfile}"
  debug "- docker_context_dir=${docker_context_dir}"
  debug "- status_file=${status_file}"
  debug "- repo_override_dir=${repo_override_dir}"
  debug "- base_revision_hash=${base_revision_hash}"
  debug "- base_revision_ref=${base_revision_ref}"

  info "Changing to clone path"
  mkdir -p "${clone_path}"
  cd "${clone_path}"

  info "Fetching and checking out changes"
  git init
  git remote add origin "${repo_url}"

  if [[ -n "${base_revision_hash}" ]]; then
    git fetch origin --depth 1 --no-tags "${base_revision_hash}"
    git fetch origin --no-tags "${head_revision_hash}"
  else
    git fetch origin --depth 2 --no-tags "${head_revision_hash}"
  fi

  git reset --hard FETCH_HEAD

  # Copies the files mounted into the repo_override_dir
  # to the clone dir
  copy_override_files() {
    info "Adding files from override dir to clone dir"

    if [[ ! -d "${repo_override_dir}" ]]; then
      info "Skipping override files. No override dir exists"
      return 0
    fi

    find -L "${repo_override_dir}" -type f -print0 | while IFS= read -r -d $'\0' repo_override_file; do
      relative_override_file="${repo_override_file:${#repo_override_dir}}"
      clone_override_file="${clone_path}${relative_override_file}"

      relative_override_dir="$(dirname "${relative_override_file}")"
      clone_override_dir="${clone_path}${relative_override_dir}"

      debug "${repo_override_file} -> ${clone_override_file}"

      mkdir -p "${clone_override_dir}"
      cp "${repo_override_file}" "${clone_override_file}"

    done

    info "Finished adding override files"
  }

  info "Checking for relevant diffs"
  if [[ -z "${docker_context_dir}" ]]; then
    info "Using empty docker context dir"
    copy_override_files
    echo "Succeeded" > "${status_file}"
    exit 0
  fi

  CHANGED_FILES="$(mktemp "/tmp/$(basename "$0").XXXXXX")"
  trap 'rm -f "${CHANGED_FILES}"' EXIT

  info "Changed files:"
  if [[ -n "${base_revision_hash}" ]]; then
    git diff --name-only "${base_revision_hash}" "${head_revision_hash}" \
      | tee "${CHANGED_FILES}"
  else
    git diff-tree --name-only --no-commit-id -r "${head_revision_hash}" \
      | tee "${CHANGED_FILES}"
  fi

  info "Checking for diff in docker file"
  if grep --fixed-strings --line-regexp "${dockerfile}" "${CHANGED_FILES}"; then
    info "Found changes in dockerfile"
    copy_override_files
    echo "Succeeded" > "${status_file}"
    exit 0
  fi

  info "Checking for diff in docker context dir"
  TRAILING_SLASH="${docker_context_dir: -1}"
  if [[ "${TRAILING_SLASH}" != / ]]; then
    docker_context_dir+=/
    debug "Added trailing slash to docker context dir: ${docker_context_dir}"
  fi

  if cut -c "-${#docker_context_dir}" "${CHANGED_FILES}" \
    | grep --fixed-strings --line-regexp "${docker_context_dir}"
  then
    info "Found changes in docker context dir"
    copy_override_files
    echo "Succeeded" > "${status_file}"
    exit 0
  fi

  warn "Did not find relevant changes. Setting Skipped in status file"
  echo "Skipped" > "${status_file}"
}

main "$@"
