import argparse
import pathlib
import re


def parse_args():
    parser = argparse.ArgumentParser(
        description="Update k8s manifests for a preview environment",
        allow_abbrev=False,
    )

    parser.add_argument(
        "--repo-url",
        type=parse_repo_url,
        required=True,
        help="the url of the git repo containing the k8s manifests",
    )
    parser.add_argument(
        "--resource-path",
        type=parse_resource_path,
        required=True,
        help="directory containing the k8s manifests to update, relative to the root of the repo",
    )
    parser.add_argument(
        "--pr-number",
        type=parse_pr_number,
        required=True,
        help="the PR number",
    )
    parser.add_argument(
        "--revision",
        type=parse_revision,
        required=True,
        help="the full commit sha being deployed",
    )
    parser.add_argument(
        "--workflow-url",
        type=parse_workflow_url,
        required=True,
        help="the url to the Argo Workflow UI of the workflow running the deploy step",
    )
    parser.add_argument(
        "--preview-url-protocol",
        type=parse_preview_url_protocol,
        required=True,
        help="the protocol used to access HTTPRoute hostnames. Either 'http' or 'https'",
    )
    parser.add_argument(
        "--preview-url-file",
        type=pathlib.Path,
        required=True,
        help="the path to write the preview url to",
    )
    return parser.parse_args()


def parse_repo_url(value):
    # Credentials (e.g. user:token@host) are rejected since the url is added to the manifests
    if not re.fullmatch(r"https?://[^\s{}@]+\.git", value):
        raise argparse.ArgumentTypeError("--repo-url must be an http(s) url ending in .git, without credentials")
    return value


def parse_resource_path(value):
    if not value or value.isspace():
        raise argparse.ArgumentTypeError(f"--resource-path cannot be blank")

    path = pathlib.Path(value)
    if not path.is_dir():
        raise argparse.ArgumentTypeError(f"--resource-path must be a directory: {value}")

    return path


def parse_pr_number(value):
    if not value.isdecimal():
        raise argparse.ArgumentTypeError(f"--pr-number must be a number: {value}")

    if value.startswith('0'):
        raise argparse.ArgumentTypeError(f"--pr-number must start with a positive number: {value}")

    return value


def parse_revision(value):
    if not re.fullmatch(r"[0-9a-f]{40}", value):
        raise argparse.ArgumentTypeError(f"--revision must be a full commit sha: {value!r}")
    return value


def parse_workflow_url(value):
    # Braces are rejected since they indicate an unresolved workflow template variable
    if not re.fullmatch(r"https?://[^\s{}]+", value):
        raise argparse.ArgumentTypeError(f"--workflow-url not a valid url: {value}")
    return value


def parse_preview_url_protocol(value):
    if value != "http" and value != "https":
        raise argparse.ArgumentTypeError(f"--preview-url-protocol must be either 'http' or 'https': {value}")
    return value
