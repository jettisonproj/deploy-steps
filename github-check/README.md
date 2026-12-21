# github-check

Starts or completes a GitHub check run, or a Gitea commit status. Available commands:

- `github-start` - Starts a GitHub check run and writes the check run id to an output file
- `github-complete` - Completes a GitHub check run based on the workflow status
- `gitea-start` - Starts a pending Gitea commit status and writes the commit sha to an output file
- `gitea-complete` - Completes a Gitea commit status based on the workflow status

Use `--help` with a command to list the required flags.
