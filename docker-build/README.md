# docker-build

Builds a docker image using BuildKit, and optionally pushes it to a registry. The build targets are:

- `test-results` - This includes running the tests in docker and capturing the expected artifacts
- `integration-test` - Verifies the test results and is capable of testing against other environments
- The final target - The application image target

Additionally:

- Checks a provided status file to skip the build if specified.
- If `--push-image` is `true`, the final and `integration-test` targets are pushed. If `false`, all targets are built but nothing is pushed
