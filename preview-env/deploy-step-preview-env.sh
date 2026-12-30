#!/bin/bash
#
# Create Kubernetes resources based on manifests in git
#
# Then, wait for the deployment to complete
#
set -o errexit
set -o nounset
set -o pipefail


cd "$(dirname "${0}")"
source ./log.sh
source ./wait-for-resource.sh


usage() {
  echo "$0 [OPTIONS]"
  echo
  echo "OPTIONS:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --repo-branch          - branch of the git repo to clone"
  echo "  --resource-path        - path to the resource inside the repo. If a directory, runs all on files in directory"
  echo "  --image-registry       - the registry of the image. Will be used as a prefix of the full image name"
  echo "  --image-repo-prefix    - the image repository prefix"
  echo "  --image-tag            - the image tag"
  echo "  --image-repo-suffix    - the image repository suffix"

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
      --repo-branch)
        repo_branch="${2}"
        shift
        shift
        ;;
      --resource-path)
        resource_path="${2}"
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
      *)
        echo "Unknown option: $1"
        usage
        ;;
    esac
  done

  debug "Deploying with parameters:"
  debug "  repo_url=${repo_url}"
  debug "  repo_branch=${repo_branch}"
  debug "  resource_path=${resource_path}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"

  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  full_test_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:${image_tag}"
  debug "Derived parameters:"
  debug "  full_image_name=${full_image_name}"
  debug "  full_test_image_name=${full_test_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Perform the subtitution
  info "Substituting image version"
  if [[ -d "${resource_path}" ]]; then
    for resource_path_part in "${resource_path}"/*; do
      if [[ -f "${resource_path_part}" ]]; then
        file_ext=${resource_path_part##*.}
        if [[ "${file_ext}" == yaml || "${file_ext}" == yml || "${file_ext}" == json ]]; then
          info "Substituting image version for: ${resource_path_part}"
          sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${resource_path_part}"
          sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:[a-zA-Z0-9_.-]+|${full_test_image_name}|g" -i "${resource_path_part}"
          sed --regexp-extended "s|(app\\.kubernetes\\.io/version[\": ]+)[a-zA-Z0-9_.-]+|\\1${image_tag}|g" -i "${resource_path_part}"
        else
          warn "Unknown file extension ${file_ext}"
        fi
      else
        # This may need an update if traversing the directory is needed
        warn "Skipping non-file: ${resource_path_part}"
      fi
    done
  elif [[ -f "${resource_path}" ]]; then
    info "Substituting image version for: ${resource_path}"
    sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}:[a-zA-Z0-9_.-]+|${full_image_name}|g" -i "${resource_path}"
    sed --regexp-extended "s|${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:[a-zA-Z0-9_.-]+|${full_test_image_name}|g" -i "${resource_path}"
    sed --regexp-extended "s|(app\\.kubernetes\\.io/version[\": ]+)[a-zA-Z0-9_.-]+|\\1${image_tag}|g" -i "${resource_path}"
  else
    error "Resource path does not exist: ${resource_path}"
    exit 1
  fi

  # todo: update the resource names so they are unique, ideally with a pr/commit prefix
  # Log Python version since that may be used in the future
  python3 -V || true
  python -V || true

  # Create the resource
  info "Creating resources"
  if [[ -d "${resource_path}" ]]; then
    for resource_path_part in "${resource_path}"/*; do
      if [[ -f "${resource_path_part}" ]]; then
        file_ext=${resource_path_part##*.}
        if [[ "${file_ext}" == yaml || "${file_ext}" == yml || "${file_ext}" == json ]]; then
          info "Substituting image version for: ${resource_path_part}"
          kubectl create -f "${resource_path_part}"
        else
          warn "Unknown file extension ${file_ext}"
        fi
      else
        # This may need an update if traversing the directory is needed
        warn "Skipping non-file: ${resource_path_part}"
      fi
    done
  elif [[ -f "${resource_path}" ]]; then
    info "Substituting image version for: ${resource_path}"
    kubectl create -f "${resource_path}"
  else
    error "Resource path does not exist: ${resource_path}"
    exit 1
  fi

  # Wait for the resource to be available
  info "Waiting for resources"
  if [[ -d "${resource_path}" ]]; then
    for resource_path_part in "${resource_path}"/*; do
      if [[ -f "${resource_path_part}" ]]; then
        file_ext=${resource_path_part##*.}
        if [[ "${file_ext}" == yaml || "${file_ext}" == yml || "${file_ext}" == json ]]; then
          info "Waiting for resource: ${resource_path_part}"
          wait-for-resource "${resource_path_part}" "${image_tag}"
        else
          warn "Unknown file extension ${file_ext}"
        fi
      else
        # This may need an update if traversing the directory is needed
        warn "Skipping non-file: ${resource_path_part}"
      fi
    done
  elif [[ -f "${resource_path}" ]]; then
    info "Waiting for resource: ${resource_path}"
    wait-for-resource "${resource_path}" "${image_tag}"
  else
    error "Resource path does not exist: ${resource_path}"
    exit 1
  fi

  echo "Succeeded"
}

main "$@"
