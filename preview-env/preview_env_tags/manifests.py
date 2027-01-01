"""Read and write k8s manifests"""
import json
import yaml

from preview_env_tags.logger import log


MANIFEST_EXTENSIONS = {".yaml", ".yml", ".json"}


def load_manifests(resource_path):
    """
    Iterate through the resource_path and return a mapping from file names to parsed resource
    """
    manifests = {}
    for resource_path_part in sorted(resource_path.iterdir()):
        if not resource_path_part.is_file():
            log.warning(f"skipping non-file: {resource_path_part}")
            continue
        if resource_path_part.suffix not in MANIFEST_EXTENSIONS:
            log.warning(f"unknown file extension for file: {resource_path_part}")
            continue

        try:
            resource_path_part_parsed = list(yaml.safe_load_all(
                resource_path_part.read_text(encoding="utf-8"),
            ))
        except (yaml.YAMLError, UnicodeDecodeError) as e:
            raise Exception(f"{resource_path_part}: failed to parse: {e}") from e

        if len(resource_path_part_parsed) != 1:
            raise Exception(f"{resource_path_part}: expected exactly one resource")

        manifest = resource_path_part_parsed[0]

        if not isinstance(manifest, dict):
            raise Exception(f"{resource_path_part}: expected a resource object")

        manifests[resource_path_part] = manifest

    if not manifests:
        raise Exception(f"{resource_path}: no manifests found")

    return manifests


def write_manifests(manifests):
    for resource_path_part, manifest in manifests.items():
        resource_path_part.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
        log.info(f"Updated {resource_path_part}")
