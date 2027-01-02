#!/usr/bin/env python3
"""
Update the k8s manifests in a directory for a preview environment

The names, selectors, and hostnames are given a suffix based on the PR number
and commit, so that each preview environment is unique and isolated from the
others. Labels and annotations are added to correlate the resources with the
execution of the preview-env deploy step.

All manifests are validated before any are written. They are written as JSON,
which is also valid YAML, to avoid changing the type of ambiguous strings.
"""
import re

from preview_env_tags.arguments import parse_args
from preview_env_tags.logger import log
from preview_env_tags.manifests import load_manifests, write_manifests

DEPLOY_REPO_URL_KEY = "jettison.io/preview-env-deploy-repo-url"
DEPLOY_REPO_PATH_KEY = "jettison.io/preview-env-deploy-repo-path"
WORKFLOW_URL_ANNOTATION = "jettison.io/preview-env-workflow-url"
PREVIEW_ENV_URL_ANNOTATION = "jettison.io/preview-env-url"


# Limit for DNS labels and k8s label values
MAX_NAME_LENGTH = 63
SHORT_REVISION_LENGTH = 7


INSTANCE_LABEL = "app.kubernetes.io/instance"
VERSION_LABEL = "app.kubernetes.io/version"


def main():
    args = parse_args()
    manifests = load_manifests(args.resource_path)
    preview_url = update_manifests(manifests, args)
    write_manifests(manifests)
    args.preview_url_file.write_text(preview_url + "\n", encoding="utf-8")
    log.info(f"wrote preview url to {args.preview_url_file}: {preview_url}")


def update_manifests(manifests, args):
    """Update the manifests in place and return the preview url"""
    base_hostname = get_base_hostname(manifests)
    log.info(f"using base hostname: {base_hostname}")

    preview_suffix = f"{args.pr_number}-{args.revision[:SHORT_REVISION_LENGTH]}"
    log.info(f"using preview suffix: {preview_suffix}")

    base_hostname_first, base_hostname_rest = base_hostname.split(".", 1)
    preview_hostname = f"{add_preview_suffix(base_hostname_first, preview_suffix)}.{base_hostname_rest}"
    preview_url = f"{args.preview_url_protocol}://{preview_hostname}"

    preview_env_labels = {
        DEPLOY_REPO_URL_KEY: to_label_value(args.repo_url),
        DEPLOY_REPO_PATH_KEY: to_label_value(str(args.resource_path)),
    }
    preview_env_annotations = {
        WORKFLOW_URL_ANNOTATION: args.workflow_url,
        DEPLOY_REPO_URL_KEY: args.repo_url,
        DEPLOY_REPO_PATH_KEY: str(args.resource_path),
        PREVIEW_ENV_URL_ANNOTATION: preview_url,
    }

    for resource_part_path, manifest in manifests.items():
        try:
            update_manifest(
                manifest,
                args,
                preview_suffix,
                preview_hostname,
                preview_env_annotations,
                preview_env_labels,
            )
        except Exception as e:
            raise Exception(f"{resource_part_path}: {e}") from e

    return preview_url


def update_manifest(
    manifest,
    args,
    preview_suffix,
    preview_hostname,
    preview_env_annotations,
    preview_env_labels,
):
    metadata = manifest["metadata"]

    metadata["name"] = add_preview_suffix(metadata["name"], preview_suffix)

    if "annotations" not in metadata:
        metadata["annotations"] = {}

    update_annotations(metadata["annotations"], preview_env_annotations)

    if "labels" not in metadata:
        metadata["labels"] = {}

    update_labels(metadata["labels"], preview_env_labels, preview_suffix)

    if manifest["kind"] == "Deployment":
        if "annotations" not in manifest["spec"]["template"]["metadata"]:
            manifest["spec"]["template"]["metadata"]["annotations"] = {}
        update_annotations(manifest["spec"]["template"]["metadata"]["annotations"], preview_env_annotations)

        update_labels(manifest["spec"]["template"]["metadata"]["labels"], preview_env_labels, preview_suffix)
        update_labels(manifest["spec"]["selector"]["matchLabels"], preview_env_labels, preview_suffix)
    elif manifest["kind"] == "Service":
        update_labels(manifest["spec"]["selector"], preview_env_labels, preview_suffix)
    elif manifest["kind"] == "HTTPRoute":
        manifest["spec"]["hostnames"] = [preview_hostname]
        for http_rule in manifest["spec"]["rules"]:
            for backend_ref in http_rule.get("backendRefs", []):
                backend_ref["name"] = add_preview_suffix(backend_ref["name"], preview_suffix)


def update_annotations(annotations, preview_env_annotations):
    for k, v in preview_env_annotations.items():
        annotations[k] = v


def update_labels(labels, preview_env_labels, preview_suffix):
    for k, v in labels.items():
        if k == VERSION_LABEL:
            continue
        labels[k] = add_preview_suffix(v, preview_suffix)

    # Insert labels
    for k, v in preview_env_labels.items():
        labels[k] = v



def get_base_hostname(manifests):
    """Return the hostname used by the HTTPRoutes"""
    base_hostname = None
    for resource_part_path, manifest in manifests.items():
        if manifest.get("kind") != "HTTPRoute":
            continue

        # A route without hostnames could take traffic from any other hostname
        hostnames = manifest["spec"]["hostnames"]
        if len(hostnames) != 1:
            raise Exception(f"{resource_part_path}: expected one HTTPRoute hostname, but got: {hostnames}")

        if base_hostname and hostnames[0] != base_hostname:
            raise Exception(f"{resource_part_path}: expected HTTPRoute hostname {base_hostname}, but got: {hostnames[0]}")
        base_hostname = hostnames[0]

    if not base_hostname:
        raise Exception("did not find an HTTPRoute hostname in the manifests")

    # The suffix is added to the first part of the hostname. Require a subdomain,
    # since this would otherwise result in a different domain
    dns_part = r"[a-z0-9]([a-z0-9-]*[a-z0-9])?"
    if not re.fullmatch(rf"{dns_part}(\.{dns_part}){{2,}}", base_hostname):
        raise Exception(
            f"expected a lowercase hostname with a subdomain (e.g. app.example.com), but got: {base_hostname}"
        )

    return base_hostname


def to_label_value(value):
    """
    Remove the http(s) scheme and the .git suffix, and substitute the characters
    which are not allowed in k8s label values

    For example, https://github.com/org/repo.git becomes github.com_org_repo
    """
    result = re.sub(r"^https?://|\.git$", "", value)
    result = re.sub(r"[^A-Za-z0-9_.-]+", "_", result)
    # Label values must start and end with an alphanumeric character
    result = result.strip("_.-")
    if len(result) > MAX_NAME_LENGTH:
        raise Exception(f"label value exceeds {MAX_NAME_LENGTH} characters: {result}")
    return result


def add_preview_suffix(value, preview_suffix):
    result = f"{value}-{preview_suffix}"
    if len(result) > MAX_NAME_LENGTH:
        raise Exception(f"exceeds {MAX_NAME_LENGTH} characters with the preview suffix: {result}")
    return result


if __name__ == "__main__":
    main()
