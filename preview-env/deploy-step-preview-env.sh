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
  echo "$0 <subcommand> [OPTIONS]"
  echo
  echo "Subcommands:"
  echo "  github - Create preview environment resources based on manifests in GitHub"
  echo "  gitea  - Create preview environment resources based on manifests in Gitea"
  echo
  echo "github options:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --repo-branch          - branch of the git repo to clone"
  echo "  --resource-path        - path to the resource directory containing k8s manifests inside the repo"
  echo "  --pr-number            - the pr number for the preview environment. Used to substitute values in the manifests"
  echo "  --workflow-url         - the url to the Argo Workflow UI of this workflow run. Added to the manifests as an annotation"
  echo "  --image-registry       - the registry of the image. Will be used as a prefix of the full image name"
  echo "  --image-repo-prefix    - the image repository prefix"
  echo "  --image-tag            - the image tag"
  echo "  --image-repo-suffix    - the image repository suffix"
  echo "  --preview-url-protocol - the protocol used to access HTTPRoute hostnames. Either 'http' or 'https'"
  echo
  echo "gitea options:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --repo-branch          - branch of the git repo to clone"
  echo "  --resource-path        - path to the resource directory containing k8s manifests inside the repo"
  echo "  --pr-number            - the pr number for the preview environment. Used to substitute values in the manifests"
  echo "  --workflow-url         - the url to the Argo Workflow UI of this workflow run. Added to the manifests as an annotation"
  echo "  --image-registry       - the registry of the image. Will be used as a prefix of the full image name"
  echo "  --image-repo-prefix    - the image repository prefix"
  echo "  --image-tag            - the image tag"
  echo "  --image-repo-suffix    - the image repository suffix"
  echo "  --preview-url-protocol - the protocol used to access HTTPRoute hostnames. Either 'http' or 'https'"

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
      preview-env-github "$@"
      ;;
    gitea)
      preview-env-gitea "$@"
      ;;
    *)
      echo "Unknown subcommand: ${subcommand}"
      usage
      ;;
  esac
}

preview-env-github() {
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
      --pr-number)
        pr_number="${2}"
        shift
        shift
        ;;
      --workflow-url)
        workflow_url="${2}"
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
      --preview-url-protocol)
        preview_url_protocol="${2}"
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
  debug "  pr_number=${pr_number}"
  debug "  workflow_url=${workflow_url}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  preview_url_protocol=${preview_url_protocol}"

  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  full_test_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:${image_tag}"
  debug "Derived parameters:"
  debug "  full_image_name=${full_image_name}"
  debug "  full_test_image_name=${full_test_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Perform the image substitution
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
  else
    error "Resource path is expected to be a directory: ${resource_path}"
    exit 1
  fi

  # Perform substitution of values for preview environment
  info "Substituting preview environment values"

  python3 /root/add-preview-environment-tags.py \
    --repo-url "${repo_url}" \
    --resource-path "${resource_path}" \
    --pr-number "${pr_number}" \
    --revision "${image_tag}" \
    --workflow-url "${workflow_url}" \
    --preview-url-protocol "${preview_url_protocol}"

  # Create the resource
  info "Creating resources"
  for resource_path_part in "${resource_path}"/*; do
    if [[ -f "${resource_path_part}" ]]; then
      file_ext=${resource_path_part##*.}
      if [[ "${file_ext}" == yaml || "${file_ext}" == yml || "${file_ext}" == json ]]; then
        info "Creating resource: ${resource_path_part}"
        kubectl create -f "${resource_path_part}"
      else
        warn "Unknown file extension ${file_ext}"
      fi
    else
      # This may need an update if traversing the directory is needed
      warn "Skipping non-file: ${resource_path_part}"
    fi
  done

  # Wait for the resource to be available
  info "Waiting for resources"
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

  echo "Succeeded"
}

preview-env-gitea() {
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
      --pr-number)
        pr_number="${2}"
        shift
        shift
        ;;
      --workflow-url)
        workflow_url="${2}"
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
      --preview-url-protocol)
        preview_url_protocol="${2}"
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
  debug "  pr_number=${pr_number}"
  debug "  workflow_url=${workflow_url}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  preview_url_protocol=${preview_url_protocol}"

  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  full_test_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:${image_tag}"
  debug "Derived parameters:"
  debug "  full_image_name=${full_image_name}"
  debug "  full_test_image_name=${full_test_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Perform the image substitution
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
  else
    error "Resource path is expected to be a directory: ${resource_path}"
    exit 1
  fi

  # Perform substitution of values for preview environment
  info "Substituting preview environment values"

  python3 /root/add-preview-environment-tags.py \
    --repo-url "${repo_url}" \
    --resource-path "${resource_path}" \
    --pr-number "${pr_number}" \
    --revision "${image_tag}" \
    --workflow-url "${workflow_url}" \
    --preview-url-protocol "${preview_url_protocol}"

  # Create the resource
  info "Creating resources"
  for resource_path_part in "${resource_path}"/*; do
    if [[ -f "${resource_path_part}" ]]; then
      file_ext=${resource_path_part##*.}
      if [[ "${file_ext}" == yaml || "${file_ext}" == yml || "${file_ext}" == json ]]; then
        info "Creating resource: ${resource_path_part}"
        kubectl create -f "${resource_path_part}"
      else
        warn "Unknown file extension ${file_ext}"
      fi
    else
      # This may need an update if traversing the directory is needed
      warn "Skipping non-file: ${resource_path_part}"
    fi
  done

  # Wait for the resource to be available
  info "Waiting for resources"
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

  echo "Succeeded"
}

main "$@"
