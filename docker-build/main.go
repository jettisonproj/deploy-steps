package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gofrs/flock"
	"github.com/lmittmann/tint"
	"github.com/spf13/cobra"
)

const (
	// Path to the buildctl executable
	// See https://github.com/moby/buildkit/blob/master/Dockerfile
	BUILDCTL_PATH = "/usr/bin/buildctl-daemonless.sh"
	// Name of the buildctl executable
	BUILDCTL_NAME = "buildctl-daemonless.sh"
	// Env var name for buildkitd flags
	BUILDKITD_FLAGS_ENV_VAR = "BUILDKITD_FLAGS"
	// Template for the buildkitd root
	BUILDKITD_ROOT_TEMPLATE = "/home/user/.local/share/buildkit-%d"
	// Name of the buildkitd root lock file. Separate from the buildkitd.lock
	// file that BuildKit uses, so it can be held through the build
	BUILDKITD_ROOT_LOCK_NAME = "docker-build.lock"
	// Max number of buildkitd roots to allow
	MAX_BUILDKITD_ROOTS = 10
	// String written to the status-path when the image build is skipped
	SKIPPED_STATUS = "Skipped"
	// Name of output tar file for the test result artifacts
	ARTIFACTS_TAR_NAME = "artifacts.tar"
	// Name of the target which runs tests and optionally generates artifacts
	TEST_RESULTS_TARGET = "test-results"
	// Name of the target for the integration test image
	TEST_TARGET = "integration-test"
)

var (
	mainCmd = &cobra.Command{
		Use:   "docker-build",
		Short: "Build a docker image for a PR or Commit",
		Long: `Builds a docker image for a PR or Commit.
Builds all layers and optionally pushes the image to a registry if successful`,
		RunE: handleMainCmd,
	}
)

func configureCmds() {
	mainFlags := mainCmd.Flags()

	mainFlags.String("clone-path", "", "the path to the cloned repo")
	mainCmd.MarkFlagRequired("clone-path")

	mainFlags.String("dockerfile", "", "the path to the dockerfile to build")
	mainCmd.MarkFlagRequired("dockerfile")

	mainFlags.String("docker-context-dir", "", "the path to the docker context used for the build")
	mainCmd.MarkFlagRequired("docker-context-dir")

	mainFlags.String(
		"status-file",
		"",
		"The path to the status file provided by the diff check. If the content is set to Skipped, "+
			"no image build is performed and the command exits successfully")
	mainCmd.MarkFlagRequired("status-file")

	mainFlags.String(
		"artifacts-dir",
		"",
		fmt.Sprintf("The directory to place the snapshot of the %s build target", TEST_RESULTS_TARGET))
	mainCmd.MarkFlagRequired("artifacts-dir")

	mainFlags.Uint(
		"num-artifacts",
		0,
		"The number of expected artifacts. If set to 0, artifacts will not be placed in the artifacts dir")
	mainCmd.MarkFlagRequired("num-artifacts")

	mainFlags.StringArray(
		"build-arg",
		nil,
		"Optional build args in the form KEY=VALUE passed to every build. Can be repeated")

	mainFlags.String("push-image", "", "if set to true, the image will be pushed to a registry")
	mainCmd.MarkFlagRequired("push-image")

	mainFlags.String("image-registry", "", "The image registry used for pushing images. Set to blank to use docker hub")
	mainCmd.MarkFlagRequired("image-registry")

	mainFlags.String("image-repo", "", "The image repo used for pushing images. Typically the repo name")
	mainCmd.MarkFlagRequired("image-repo")

	mainFlags.String(
		"dockerfile-dir",
		"",
		"The dockerfile-dir is used as a suffix in the image repo. "+
			"This can be blank, but can be set to distinguish images in a monorepo. "+
			"The full image format is: <image-registry><image-repo><dockerfile-dir>:<revision>")
	mainCmd.MarkFlagRequired("dockerfile-dir")

	mainFlags.String("revision-hash", "", "the revision id (e.g. commit sha hash)")
	mainCmd.MarkFlagRequired("revision-hash")
}

func handleMainCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	mainFlags := cmd.Flags()

	clonePath, err := mainFlags.GetString("clone-path")
	if err != nil {
		return fmt.Errorf("error processing clone-path flag: %s", err)
	}

	dockerfile, err := mainFlags.GetString("dockerfile")
	if err != nil {
		return fmt.Errorf("error processing dockerfile flag: %s", err)
	}

	dockerContextDir, err := mainFlags.GetString("docker-context-dir")
	if err != nil {
		return fmt.Errorf("error processing docker-context-dir flag: %s", err)
	}

	statusFile, err := mainFlags.GetString("status-file")
	if err != nil {
		return fmt.Errorf("error processing status-file flag: %s", err)
	}

	artifactsDir, err := mainFlags.GetString("artifacts-dir")
	if err != nil {
		return fmt.Errorf("error processing artifacts-dir flag: %s", err)
	}

	numArtifacts, err := mainFlags.GetUint("num-artifacts")
	if err != nil {
		return fmt.Errorf("error processing num-artifacts flag: %s", err)
	}

	buildArgs, err := mainFlags.GetStringArray("build-arg")
	if err != nil {
		return fmt.Errorf("error processing build-arg flag: %s", err)
	}

	pushImage, err := mainFlags.GetString("push-image")
	if err != nil {
		return fmt.Errorf("error processing push-image flag: %s", err)
	}
	if pushImage != "true" && pushImage != "false" {
		return fmt.Errorf("the --push-image flag must be true or false, but got: %s", pushImage)
	}

	imageRegistry, err := mainFlags.GetString("image-registry")
	if err != nil {
		return fmt.Errorf("error processing image-registry flag: %s", err)
	}

	imageRepo, err := mainFlags.GetString("image-repo")
	if err != nil {
		return fmt.Errorf("error processing image-repo flag: %s", err)
	}

	dockerfileDir, err := mainFlags.GetString("dockerfile-dir")
	if err != nil {
		return fmt.Errorf("error processing dockerfile-dir flag: %s", err)
	}

	revisionHash, err := mainFlags.GetString("revision-hash")
	if err != nil {
		return fmt.Errorf("error processing revision-hash flag: %s", err)
	}

	// Done parsing flags. Silence usage when the next error is encountered
	cmd.SilenceUsage = true

	// Print command flags
	slog.Debug("Docker Build with params:")
	slog.Debug(fmt.Sprintf("- clonePath: %s", clonePath))
	slog.Debug(fmt.Sprintf("- dockerfile: %s", dockerfile))
	slog.Debug(fmt.Sprintf("- dockerContextDir: %s", dockerContextDir))
	slog.Debug(fmt.Sprintf("- statusFile: %s", statusFile))
	slog.Debug(fmt.Sprintf("- artifactsDir: %s", artifactsDir))
	slog.Debug(fmt.Sprintf("- numArtifacts: %d", numArtifacts))
	slog.Debug(fmt.Sprintf("- buildArgs: %q", buildArgs))
	slog.Debug(fmt.Sprintf("- pushImage: %s", pushImage))
	slog.Debug(fmt.Sprintf("- imageRegistry: %s", imageRegistry))
	slog.Debug(fmt.Sprintf("- imageRepo: %s", imageRepo))
	slog.Debug(fmt.Sprintf("- dockerfileDir: %s", dockerfileDir))
	slog.Debug(fmt.Sprintf("- revisionHash: %s", revisionHash))

	// Check status file and skip build if necessary
	skipped, err := isBuildSkipped(statusFile)
	if err != nil {
		return fmt.Errorf("error checking skip status: %s", err)
	}
	if skipped {
		slog.Warn("Build is skipped. Exiting early")
		return nil
	}
	slog.Info("Continuing build")

	dockerfileDirPath, dockerfileName := filepath.Split(dockerfile)

	baseBuildArgs := []string{
		BUILDCTL_NAME,
		"build",
		"--frontend",
		"gateway.v0",
		"--opt",
		"source=docker/dockerfile:1",
		"--opt",
		fmt.Sprintf("filename=%s", dockerfileName),
		"--local",
		fmt.Sprintf("context=%s/%s", clonePath, dockerContextDir),
		"--local",
		fmt.Sprintf("dockerfile=%s/%s", clonePath, dockerfileDirPath),
		"--progress",
		"plain",
	}

	baseBuildArgs = append(baseBuildArgs, getBuildArgOpts(buildArgs)...)

	// Build the test results image
	buildTestResultsImgArgs := slices.Concat(baseBuildArgs, []string{
		"--opt",
		fmt.Sprintf("target=%s", TEST_RESULTS_TARGET),
	})

	if numArtifacts > 0 {
		buildTestResultsImgArgs = append(
			buildTestResultsImgArgs,
			"--output",
			fmt.Sprintf("type=tar,dest=%s/%s", artifactsDir, ARTIFACTS_TAR_NAME),
		)
	}

	buildkitdEnviron, buildkitdRootLock, err := getBuildkitdEnviron()
	if err != nil {
		return fmt.Errorf("error getting buildkitd environ: %s", err)
	}
	defer releaseLock(buildkitdRootLock)

	slog.Info(fmt.Sprintf(
		"Starting test results image build using %s with args %s and environ %s",
		BUILDCTL_PATH,
		buildTestResultsImgArgs,
		buildkitdEnviron,
	))

	buildTestResultsImgCmd := exec.Cmd{
		Path:   BUILDCTL_PATH,
		Args:   buildTestResultsImgArgs,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}

	buildTestResultsImgCmd.Env = append(
		buildTestResultsImgCmd.Environ(),
		buildkitdEnviron,
	)

	err = buildTestResultsImgCmd.Run()
	if err != nil {
		return fmt.Errorf("test results image build failed: %s", err)
	}

	// Extract test result artifacts if artifacts are expected
	if numArtifacts > 0 {
		err = untar(fmt.Sprintf("%s/%s", artifactsDir, ARTIFACTS_TAR_NAME), artifactsDir)
		if err != nil {
			return fmt.Errorf("failed to extract test result artifacts: %s", err)
		}
	}

	// Build the integration test image
	buildTestImgArgs := slices.Concat(baseBuildArgs, []string{
		"--opt",
		fmt.Sprintf("target=%s", TEST_TARGET),
	})

	if pushImage == "true" {
		buildTestImgArgs = append(
			buildTestImgArgs,
			"--output",
			fmt.Sprintf(
				"type=image,name=%s%s%s-%s:%s,push=true",
				imageRegistry,
				imageRepo,
				dockerfileDir,
				TEST_TARGET,
				revisionHash,
			),
		)
	}

	slog.Info(fmt.Sprintf(
		"Starting integration test image build using %s with args %s and environ %s",
		BUILDCTL_PATH,
		buildTestImgArgs,
		buildkitdEnviron,
	))

	buildTestImgCmd := exec.Cmd{
		Path:   BUILDCTL_PATH,
		Args:   buildTestImgArgs,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}

	buildTestImgCmd.Env = append(
		buildTestImgCmd.Environ(),
		buildkitdEnviron,
	)

	err = buildTestImgCmd.Run()
	if err != nil {
		return fmt.Errorf("integration test image build failed: %s", err)
	}

	// Build the image
	buildImgArgs := baseBuildArgs
	if pushImage == "true" {
		buildImgArgs = slices.Concat(
			baseBuildArgs,
			[]string{
				"--output",
				fmt.Sprintf(
					"type=image,name=%s%s%s:%s,push=true",
					imageRegistry,
					imageRepo,
					dockerfileDir,
					revisionHash,
				),
			},
		)
	}

	slog.Info(fmt.Sprintf(
		"Starting image build using %s with args %s and environ %s",
		BUILDCTL_PATH,
		buildImgArgs,
		buildkitdEnviron,
	))

	buildImgCmd := exec.Cmd{
		Path:   BUILDCTL_PATH,
		Args:   buildImgArgs,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}

	buildImgCmd.Env = append(
		buildImgCmd.Environ(),
		buildkitdEnviron,
	)

	err = buildImgCmd.Run()
	if err != nil {
		return fmt.Errorf("image build failed: %s", err)
	}

	return nil

}

func isBuildSkipped(statusFile string) (bool, error) {
	slog.Info("Checking status file for skipped status")

	bytes, err := os.ReadFile(statusFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			slog.Info("Continuing build due to no status file found")
			return false, nil
		}
		return false, err
	}
	skippedStatus := strings.TrimSpace(string(bytes))
	return skippedStatus == SKIPPED_STATUS, nil
}

func untar(tarPath string, targetDir string) error {
	file, err := os.Open(tarPath)
	if err != nil {
		return fmt.Errorf("failed to open tar file %s: %s", tarPath, err)
	}
	defer file.Close()

	tarReader := tar.NewReader(file)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			return nil
		}

		if err != nil {
			return fmt.Errorf("failed while reading tar file %s: %s", tarPath, err)
		}

		if header == nil {
			slog.Warn("tar file has empty header. Skipping...", "tarPath", tarPath)
			continue
		}

		target := filepath.Join(targetDir, filepath.Clean(header.Name))

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, header.FileInfo().Mode()); err != nil {
				return fmt.Errorf("error extracting dir %s from tar %s: %s", target, tarPath, err)
			}

		case tar.TypeReg:
			outFile, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR|os.O_TRUNC, header.FileInfo().Mode())
			if err != nil {
				return fmt.Errorf("error extracting file %s from tar %s: %s", target, tarPath, err)
			}

			// Copy contents from the tar reader to the file
			if _, err := io.Copy(outFile, tarReader); err != nil {
				if closeErr := outFile.Close(); closeErr != nil {
					slog.Warn(fmt.Sprintf("error closing file %s from tar %s after copy error: %s", target, tarPath, closeErr))
				}
				return fmt.Errorf("error copying file %s from tar %s: %s", target, tarPath, err)
			}
			err = outFile.Close()
			if err != nil {
				return fmt.Errorf("error closing file %s from tar %s: %s", target, tarPath, err)
			}
		}
	}
}

func getBuildkitdEnviron() (string, *flock.Flock, error) {
	buildkitdRoot, buildkitdRootLock, err := getBuildkitdRoot()
	if err != nil {
		return "", nil, err
	}

	return fmt.Sprintf(
		"%s=--oci-worker-no-process-sandbox --root %s",
		BUILDKITD_FLAGS_ENV_VAR,
		buildkitdRoot,
	), buildkitdRootLock, nil
}

// Get an unused buildkitd root by checking for file locks. This is a lock on top
// of the one used by BuildKit, so that it can be held through the build. See:
// https://github.com/moby/buildkit/blob/master/cmd/buildkitd/main.go
func getBuildkitdRoot() (string, *flock.Flock, error) {
	for i := 1; i < MAX_BUILDKITD_ROOTS; i += 1 {

		buildkitdRoot := fmt.Sprintf(BUILDKITD_ROOT_TEMPLATE, i)
		if err := os.MkdirAll(buildkitdRoot, 0755); err != nil {
			return "", nil, fmt.Errorf("failed to create buildkitd root: %s", err)
		}

		buildkitdRootLockPath := filepath.Join(buildkitdRoot, BUILDKITD_ROOT_LOCK_NAME)

		buildkitdRootLock := flock.New(buildkitdRootLockPath)
		isBuildkitdRootLocked, err := buildkitdRootLock.TryLock()

		if err != nil {
			return "", nil, fmt.Errorf("failed to lock %s: %s", buildkitdRootLockPath, err)
		}

		if isBuildkitdRootLocked {
			return buildkitdRoot, buildkitdRootLock, nil
		}
	}

	return "", nil, fmt.Errorf(
		"reached the max number of buildkitd build roots while creating %s",
		fmt.Sprintf(BUILDKITD_ROOT_TEMPLATE, MAX_BUILDKITD_ROOTS),
	)
}

// Converts KEY=VALUE build args to buildctl --opt build-arg:KEY=VALUE options
func getBuildArgOpts(buildArgs []string) []string {
	buildArgOpts := make([]string, 0, 2*len(buildArgs))
	for _, buildArg := range buildArgs {
		buildArgOpts = append(buildArgOpts, "--opt", fmt.Sprintf("build-arg:%s", buildArg))
	}
	return buildArgOpts
}

func setupLogger() {
	loggerOpts := &tint.Options{
		Level:       slog.LevelDebug,
		ReplaceAttr: setupLogAttrs,
	}
	logger := slog.New(tint.NewTextHandler(os.Stdout, loggerOpts))

	slog.SetDefault(logger)
}

// Set up slog to drop the timestamp since it is already provided by k8s
func setupLogAttrs(groups []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}

func releaseLock(buildkitdRootLock *flock.Flock) {
	if err := buildkitdRootLock.Unlock(); err != nil {
		slog.Warn(fmt.Sprintf("failed to unlock %s: %s", buildkitdRootLock.Path(), err))
	}
}

func main() {
	setupLogger()
	configureCmds()
	if err := mainCmd.Execute(); err != nil {
		slog.Error(fmt.Sprintf("error executing command: %s", err))
		os.Exit(1)
	}
}
