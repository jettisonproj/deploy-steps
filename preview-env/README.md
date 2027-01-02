# deploy-steps-preview-env

Steps:
- Deploys a new version of a resource by creating ephemeral Kubernetes resources, based on manifests in git
- Waits for the new version to be released
- Posts a comment with the preview url on the GitHub or Gitea PR

## Tests

The end to end test for the Python code is run when building the `test-results` target of the Dockerfile.
To run it locally (requires PyYAML):

```bash
cd preview-env
python3 tests/run-e2e-tests.py
```
