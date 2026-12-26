#!/bin/bash
#
# Update a Kubernetes resource by pushing to a git repo.
#
# Then, this script will sync the application with ArgoCD
# and wait for the deployment to complete
#
set -o errexit
set -o nounset
set -o pipefail


cd "$(dirname "${0}")"
source ./log.sh
source ./generate-github-installation-access-token.sh
source ./wait-for-resource.sh
source ./git-push.sh


usage() {
  echo "$0 <subcommand> [OPTIONS]"
  echo
  echo "Subcommands:"
  echo "  github - Update k8s resources by pushing to GitHub"
  echo "  gitea  - Update k8s resources by pushing to Gitea"
  echo
  echo "github options:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --repo-branch          - branch of the git repo to clone"
  echo "  --app-id               - GitHub App ID"
  echo "  --app-user-id          - GitHub App User ID"
  echo "  --app-user-name        - GitHub App User Name"
  echo "  --key-path             - path to the private key of the GitHub App"
  echo "  --resource-path        - path to the resource inside the repo. If a directory, runs all on files in directory"
  echo "  --image-registry       - the registry of the image. Will be used as a prefix of the full image name"
  echo "  --image-repo-prefix    - the image repository prefix"
  echo "  --image-tag            - the image tag"
  echo "  --image-repo-suffix    - the image repository suffix"
  echo "  --argocd-app-namespace - the ArgoCD app namespace"
  echo "  --argocd-app-name      - the ArgoCD app name"
  echo "  --status-file          - the path to write the status to. The value is set to Skipped if the ArgoCD"
  echo "                           application sync policy is not enabled or no changes were made"
  echo
  echo "gitea options:"
  echo "  --repo-url             - url of the git repo to clone"
  echo "  --repo-branch          - branch of the git repo to clone"
  echo "  --gitea-base-url       - the gitea base url. e.g. http://gitea:3000"
  echo "  --config-path          - path to the config.json of the gitea user, with its username, email and token"
  echo "  --resource-path        - path to the resource inside the repo. If a directory, runs all on files in directory"
  echo "  --image-registry       - the registry of the image. Will be used as a prefix of the full image name"
  echo "  --image-repo-prefix    - the image repository prefix"
  echo "  --image-tag            - the image tag"
  echo "  --image-repo-suffix    - the image repository suffix"
  echo "  --argocd-app-namespace - the ArgoCD app namespace"
  echo "  --argocd-app-name      - the ArgoCD app name"
  echo "  --status-file          - the path to write the status to. The value is set to Skipped if the ArgoCD"
  echo "                           application sync policy is not enabled or no changes were made"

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
      argocd-deploy-github "$@"
      ;;
    gitea)
      argocd-deploy-gitea "$@"
      ;;
    *)
      echo "Unknown subcommand: ${subcommand}"
      usage
      ;;
  esac
}

argocd-deploy-github() {
  # Parse Arguments
  while [[ "$#" -gt 0 ]]; do
    case "$1" in
      --created-pr-number-file)
        created_pr_number_file="${2}"
        shift
        shift
        ;;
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
      --argocd-app-namespace)
        argocd_app_namespace="${2}"
        shift
        shift
        ;;
      --argocd-app-name)
        argocd_app_name="${2}"
        shift
        shift
        ;;
      --status-file)
        status_file="${2}"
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
  debug "  app_id=${app_id}"
  debug "  app_user_id=${app_user_id}"
  debug "  app_user_name=${app_user_name}"
  debug "  key_path=${key_path}"
  debug "  resource_path=${resource_path}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  argocd_app_namespace=${argocd_app_namespace}"
  debug "  argocd_app_name=${argocd_app_name}"
  debug "  status_file=${status_file}"

  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  full_test_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:${image_tag}"
  debug "Derived parameters:"
  debug "  full_image_name=${full_image_name}"
  debug "  full_test_image_name=${full_test_image_name}"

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

  # Commit and push to git
  info "Pushing to git"
  if git diff --quiet; then
    warn "No changes to commit"
    warn "Exiting early. Setting Skipped in status file"
    echo "Skipped" > "${status_file}"
    exit 0
  fi
  git commit -am "Bump ${resource_path} to \`${image_tag:0:8}\`

  Bump resource ${resource_path} to version:
  [\`${image_tag}\`](https://github.com/${image_repo_prefix}/commit/${image_tag})"

  new_repo_url="${repo_url/github.com/${app_user_name}:${gh_access_token}@github.com}"
  git remote set-url origin "${new_repo_url}"
  git-push "${repo_branch}"

  # Skip the sync if the ArgoCD application is paused
  info "Checking if the ArgoCD application is paused"
  argocd_app_enabled_status="$(
    curl \
    --silent \
    --show-error \
    --fail \
    "http://jettison-api-service.jettisonproj:2846/api/v1/namespaces/${argocd_app_namespace}/applications/${argocd_app_name}" \
    | jq -r '.spec.syncPolicy.automated.enabled'
  )"

  if [[ "${argocd_app_enabled_status}" == true ]]; then
    info "ArgoCD application is enabled. Continuing"
  else
    warn "ArgoCD application is NOT enabled. Setting Skipped in status file"
    echo "Skipped" > "${status_file}"
    exit 0
  fi

  # Sync the ArgoCD application
  info "Syncing the ArgoCD application"
  curl \
    --silent \
    --show-error \
    --fail \
    --request POST \
    "http://jettison-api-service.jettisonproj:2846/api/v1/namespaces/${argocd_app_namespace}/applications/${argocd_app_name}/sync"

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

  echo "Succeeded" > "${status_file}"
}

argocd-deploy-gitea() {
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
      --user-name)
        user_name="${2}"
        shift
        shift
        ;;
      --user-email)
        user_email="${2}"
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
      --argocd-app-namespace)
        argocd_app_namespace="${2}"
        shift
        shift
        ;;
      --argocd-app-name)
        argocd_app_name="${2}"
        shift
        shift
        ;;
      --status-file)
        status_file="${2}"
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
  debug "  gitea_base_url=${gitea_base_url}"
  debug "  config_path=${config_path}"
  debug "  resource_path=${resource_path}"
  debug "  image_registry=${image_registry}"
  debug "  image_repo_prefix=${image_repo_prefix}"
  debug "  image_tag=${image_tag}"
  debug "  image_repo_suffix=${image_repo_suffix}"
  debug "  argocd_app_namespace=${argocd_app_namespace}"
  debug "  argocd_app_name=${argocd_app_name}"
  debug "  status_file=${status_file}"

  user_name="$(jq -re '.username' "${config_path}")"
  user_email="$(jq -re '.email' "${config_path}")"
  gitea_token="$(jq -re '.token' "${config_path}")"
  full_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}:${image_tag}"
  full_test_image_name="${image_registry}${image_repo_prefix}${image_repo_suffix}-integration-test:${image_tag}"
  debug "Derived parameters:"
  debug "  user_email=${user_email}"
  debug "  user_name=${user_name}"
  debug "  gitea_token=***"
  debug "  full_image_name=${full_image_name}"
  debug "  full_test_image_name=${full_test_image_name}"

  # Clone the repo
  info "Cloning the repo"
  git clone --depth 1 --branch "${repo_branch}" --single-branch "${repo_url}" /repo
  cd /repo

  # Configure git
  info "Configuring git"
  git config user.name "${user_name}"
  git config user.email "${user_email}"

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

  # Commit and push to git
  info "Pushing to git"
  if git diff --quiet; then
    warn "No changes to commit"
    warn "Exiting early. Setting Skipped in status file"
    echo "Skipped" > "${status_file}"
    exit 0
  fi
  git commit -am "Bump ${resource_path} to \`${image_tag:0:8}\`

  Bump resource ${resource_path} to version:
  [\`${image_tag}\`](${gitea_base_url}/${image_repo_prefix}/commit/${image_tag})"

  # The credentials are added after the url scheme, e.g.
  # http://gitea:3000/org/repo.git -> http://<user>:<token>@gitea:3000/org/repo.git
  new_repo_url="${repo_url/:\/\//://${user_name}:${gitea_token}@}"
  git remote set-url origin "${new_repo_url}"
  git-push "${repo_branch}"

  # Skip the sync if the ArgoCD application is paused
  info "Checking if the ArgoCD application is paused"
  argocd_app_enabled_status="$(
    curl \
    --silent \
    --show-error \
    --fail \
    "http://jettison-api-service.jettisonproj:2846/api/v1/namespaces/${argocd_app_namespace}/applications/${argocd_app_name}" \
    | jq -r '.spec.syncPolicy.automated.enabled'
  )"

  if [[ "${argocd_app_enabled_status}" == true ]]; then
    info "ArgoCD application is enabled. Continuing"
  else
    warn "ArgoCD application is NOT enabled. Setting Skipped in status file"
    echo "Skipped" > "${status_file}"
    exit 0
  fi

  # Sync the ArgoCD application
  info "Syncing the ArgoCD application"
  curl \
    --silent \
    --show-error \
    --fail \
    --request POST \
    "http://jettison-api-service.jettisonproj:2846/api/v1/namespaces/${argocd_app_namespace}/applications/${argocd_app_name}/sync"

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

  echo "Succeeded" > "${status_file}"
}

main "$@"
