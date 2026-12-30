# deploy-steps-create-pr

Create a new pr in a specified repo after substituting an image tag.

Works regardless of the image-registry, since this may differ across
environments.

Steps:
- Clones the target repo
- Substitutes the image tags
- Create a pr with the changes
