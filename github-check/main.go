package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/lmittmann/tint"
	"github.com/spf13/cobra"
)

const (
	// Base url of the GitHub API
	GITHUB_API_URL = "https://api.github.com"
	// Version of the GitHub API
	GITHUB_API_VERSION = "2022-11-28"
	// Timeout for each GitHub API request
	GITHUB_API_TIMEOUT = 30 * time.Second
	// Max number of redirects to follow
	MAX_REDIRECTS = 10
)

var (
	mainCmd = &cobra.Command{
		Use:   "github-check",
		Short: "Start or complete a GitHub check run",
		Long:  `Starts or completes a GitHub check run for an Argo workflow`,
		RunE:  handleMainCmd,
	}
	startCmd = &cobra.Command{
		Use:   "start",
		Short: "Start a GitHub check run",
		Long: `Starts a GitHub check run for a commit.
The id of the check run is written to the output file, so it can be completed later`,
		RunE: handleStartCmd,
	}
	completeCmd = &cobra.Command{
		Use:   "complete",
		Short: "Complete a GitHub check run",
		Long: `Completes a GitHub check run.
The conclusion of the check run is based on the workflow status`,
		RunE: handleCompleteCmd,
	}
)

type checkRunOutput struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

type createCheckRunRequest struct {
	Name       string         `json:"name"`
	HeadSha    string         `json:"head_sha"`
	DetailsUrl string         `json:"details_url"`
	Status     string         `json:"status"`
	Output     checkRunOutput `json:"output"`
}

type updateCheckRunRequest struct {
	Conclusion string         `json:"conclusion"`
	Output     checkRunOutput `json:"output"`
}

func configureCmds() {
	startFlags := startCmd.Flags()

	startFlags.Int64("app-id", 0, "the GitHub App ID")
	startCmd.MarkFlagRequired("app-id")

	startFlags.String("key-path", "", "the path to the private key of the GitHub App")
	startCmd.MarkFlagRequired("key-path")

	startFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	startCmd.MarkFlagRequired("repo-short")

	startFlags.String("details-url", "", "the url to the Workflow UI")
	startCmd.MarkFlagRequired("details-url")

	startFlags.String("event-type", "", "the event type. Used in the GitHub check description")
	startCmd.MarkFlagRequired("event-type")

	startFlags.String("head-sha", "", "the head commit sha")
	startCmd.MarkFlagRequired("head-sha")

	startFlags.String("output-file", "", "the output file to contain the id of the started GitHub check run")
	startCmd.MarkFlagRequired("output-file")

	completeFlags := completeCmd.Flags()

	completeFlags.Int64("app-id", 0, "the GitHub App ID")
	completeCmd.MarkFlagRequired("app-id")

	completeFlags.String("key-path", "", "the path to the private key of the GitHub App")
	completeCmd.MarkFlagRequired("key-path")

	completeFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	completeCmd.MarkFlagRequired("repo-short")

	completeFlags.String("details-url", "", "the url to the Workflow UI")
	completeCmd.MarkFlagRequired("details-url")

	completeFlags.String("event-type", "", "the event type. Used in the GitHub check description")
	completeCmd.MarkFlagRequired("event-type")

	completeFlags.Int64("check-run-id", 0, "the id of the check run to complete")
	completeCmd.MarkFlagRequired("check-run-id")

	completeFlags.String("workflow-status", "", "the completion status of the workflow (Succeeded, Failed, or Error)")
	completeCmd.MarkFlagRequired("workflow-status")

	mainCmd.AddCommand(startCmd, completeCmd)
}

func handleMainCmd(cmd *cobra.Command, args []string) error {
	return fmt.Errorf("must specify a subcommand")
}

func handleStartCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	startFlags := cmd.Flags()

	appId, err := startFlags.GetInt64("app-id")
	if err != nil {
		return fmt.Errorf("error processing start app-id flag: %s", err)
	}

	keyPath, err := startFlags.GetString("key-path")
	if err != nil {
		return fmt.Errorf("error processing start key-path flag: %s", err)
	}

	repoShort, err := startFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing start repo-short flag: %s", err)
	}

	detailsUrl, err := startFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing start details-url flag: %s", err)
	}

	eventType, err := startFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing start event-type flag: %s", err)
	}

	headSha, err := startFlags.GetString("head-sha")
	if err != nil {
		return fmt.Errorf("error processing start head-sha flag: %s", err)
	}

	outputFile, err := startFlags.GetString("output-file")
	if err != nil {
		return fmt.Errorf("error processing start output-file flag: %s", err)
	}

	// Done parsing flags. Silence usage when the next error is encountered
	cmd.SilenceUsage = true

	// Print command flags
	slog.Debug("Starting check run with params:")
	slog.Debug(fmt.Sprintf("- appId: %d", appId))
	slog.Debug(fmt.Sprintf("- keyPath: %s", keyPath))
	slog.Debug(fmt.Sprintf("- repoShort: %s", repoShort))
	slog.Debug(fmt.Sprintf("- detailsUrl: %s", detailsUrl))
	slog.Debug(fmt.Sprintf("- eventType: %s", eventType))
	slog.Debug(fmt.Sprintf("- headSha: %s", headSha))
	slog.Debug(fmt.Sprintf("- outputFile: %s", outputFile))

	slog.Info("Fetching GitHub Access Token")
	accessToken, err := getInstallationAccessToken(appId, keyPath, repoShort)
	if err != nil {
		return fmt.Errorf("error fetching GitHub access token: %s", err)
	}

	slog.Info("Starting GitHub check run")
	request := &createCheckRunRequest{
		Name:       fmt.Sprintf("Jettison %s Flow", eventType),
		HeadSha:    headSha,
		DetailsUrl: detailsUrl,
		Status:     "in_progress",
		Output: checkRunOutput{
			Title: fmt.Sprintf("Jettison %s Flow for CI/CD", eventType),
			Summary: fmt.Sprintf(
				"Runs the %s flow in an Argo workflow. See the [workflow link](%s) for more details",
				eventType,
				detailsUrl,
			),
		},
	}
	var checkRun struct {
		Id int64 `json:"id"`
	}
	err = sendGitHubRequest(
		http.MethodPost,
		fmt.Sprintf("/repos/%s/check-runs", repoShort),
		accessToken,
		request,
		&checkRun,
	)
	if err != nil {
		return fmt.Errorf("error starting GitHub check run: %s", err)
	}
	if checkRun.Id == 0 {
		return fmt.Errorf("error starting GitHub check run: no check run id found for %s", repoShort)
	}
	slog.Info(fmt.Sprintf("Started GitHub check run with id %d", checkRun.Id))

	// Write the check run id so it can be completed later
	err = os.WriteFile(outputFile, fmt.Appendf(nil, "%d\n", checkRun.Id), 0644)
	if err != nil {
		return fmt.Errorf("error writing check run id: %s", err)
	}

	return nil
}

func handleCompleteCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	completeFlags := cmd.Flags()

	appId, err := completeFlags.GetInt64("app-id")
	if err != nil {
		return fmt.Errorf("error processing complete app-id flag: %s", err)
	}

	keyPath, err := completeFlags.GetString("key-path")
	if err != nil {
		return fmt.Errorf("error processing complete key-path flag: %s", err)
	}

	repoShort, err := completeFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing complete repo-short flag: %s", err)
	}

	detailsUrl, err := completeFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing complete details-url flag: %s", err)
	}

	eventType, err := completeFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing complete event-type flag: %s", err)
	}

	checkRunId, err := completeFlags.GetInt64("check-run-id")
	if err != nil {
		return fmt.Errorf("error processing complete check-run-id flag: %s", err)
	}

	workflowStatus, err := completeFlags.GetString("workflow-status")
	if err != nil {
		return fmt.Errorf("error processing complete workflow-status flag: %s", err)
	}

	// Done parsing flags. Silence usage when the next error is encountered
	cmd.SilenceUsage = true

	// Print command flags
	slog.Debug("Completing check run with params:")
	slog.Debug(fmt.Sprintf("- appId: %d", appId))
	slog.Debug(fmt.Sprintf("- keyPath: %s", keyPath))
	slog.Debug(fmt.Sprintf("- repoShort: %s", repoShort))
	slog.Debug(fmt.Sprintf("- detailsUrl: %s", detailsUrl))
	slog.Debug(fmt.Sprintf("- eventType: %s", eventType))
	slog.Debug(fmt.Sprintf("- checkRunId: %d", checkRunId))
	slog.Debug(fmt.Sprintf("- workflowStatus: %s", workflowStatus))

	slog.Info("Determining final status")
	var conclusion string
	switch workflowStatus {
	case "Succeeded":
		conclusion = "success"
	case "Failed", "Error":
		conclusion = "failure"
	default:
		return fmt.Errorf("unknown workflow status to handle: %s", workflowStatus)
	}

	slog.Info("Fetching GitHub Access Token")
	accessToken, err := getInstallationAccessToken(appId, keyPath, repoShort)
	if err != nil {
		return fmt.Errorf("error fetching GitHub access token: %s", err)
	}

	slog.Info("Completing GitHub check run")
	request := &updateCheckRunRequest{
		Conclusion: conclusion,
		Output: checkRunOutput{
			Title: fmt.Sprintf("Jettison %s Flow for CI/CD", eventType),
			Summary: fmt.Sprintf(
				"The %s flow completed with status **%s**. See the [Argo workflow link](%s) for more details",
				eventType,
				workflowStatus,
				detailsUrl,
			),
		},
	}
	err = sendGitHubRequest(
		http.MethodPatch,
		fmt.Sprintf("/repos/%s/check-runs/%d", repoShort, checkRunId),
		accessToken,
		request,
		nil,
	)
	if err != nil {
		return fmt.Errorf("error completing GitHub check run: %s", err)
	}
	slog.Info(fmt.Sprintf("Completed GitHub check run with conclusion %s", conclusion))

	return nil
}

// Generates a GitHub Installation Access Token. See:
// https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app
func getInstallationAccessToken(appId int64, keyPath string, repoShort string) (string, error) {
	privateKey, err := readPrivateKey(keyPath)
	if err != nil {
		return "", err
	}

	jwt, err := generateJwt(appId, privateKey, time.Now())
	if err != nil {
		return "", err
	}

	var installation struct {
		Id int64 `json:"id"`
	}
	err = sendGitHubRequest(http.MethodGet, fmt.Sprintf("/repos/%s/installation", repoShort), jwt, nil, &installation)
	if err != nil {
		return "", err
	}
	if installation.Id == 0 {
		return "", fmt.Errorf("no installation id found for %s", repoShort)
	}

	var accessToken struct {
		Token string `json:"token"`
	}
	err = sendGitHubRequest(
		http.MethodPost,
		fmt.Sprintf("/app/installations/%d/access_tokens", installation.Id),
		jwt,
		nil,
		&accessToken,
	)
	if err != nil {
		return "", err
	}
	if accessToken.Token == "" {
		return "", fmt.Errorf("no access token found for %s", repoShort)
	}
	return accessToken.Token, nil
}

// Sends a GitHub API request. The request body and response are optional
func sendGitHubRequest(method string, path string, token string, requestBody any, response any) error {
	var body io.Reader
	if requestBody != nil {
		requestBytes, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("failed to encode request for %s %s: %s", method, path, err)
		}
		body = bytes.NewReader(requestBytes)
	}

	req, err := http.NewRequest(method, GITHUB_API_URL+path, body)
	if err != nil {
		return fmt.Errorf("failed to create request for %s %s: %s", method, path, err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", GITHUB_API_VERSION)
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	httpClient := &http.Client{
		Timeout:       GITHUB_API_TIMEOUT,
		CheckRedirect: checkRedirect,
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %s", err)
	}
	defer resp.Body.Close()

	responseBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response for %s %s: %s", method, path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s returned status %s: %s", method, path, resp.Status, responseBytes)
	}

	if response != nil {
		if err := json.Unmarshal(responseBytes, response); err != nil {
			return fmt.Errorf("failed to decode response for %s %s: %s", method, path, err)
		}
	}
	return nil
}

// By default, the http client changes writes to a GET for some redirects.
// Return an error instead, since the write would be silently dropped
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= MAX_REDIRECTS {
		return fmt.Errorf("stopped after %d redirects", MAX_REDIRECTS)
	}
	if req.Method != via[0].Method {
		return fmt.Errorf("redirect changed method from %s to %s", via[0].Method, req.Method)
	}
	return nil
}

// Read an RSA private key from a PEM file. GitHub generates keys in the
// PKCS#1 format, but PKCS#8 is also supported
func readPrivateKey(keyPath string) (*rsa.PrivateKey, error) {
	keyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read private key: %s", err)
	}

	block, _ := pem.Decode(keyBytes)
	if block == nil {
		return nil, fmt.Errorf("no PEM data found in private key %s", keyPath)
	}

	if block.Type == "RSA PRIVATE KEY" {
		privateKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key %s: %s", keyPath, err)
		}
		return privateKey, nil
	}

	parsedKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key %s: %s", keyPath, err)
	}
	privateKey, ok := parsedKey.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key %s is not an RSA key", keyPath)
	}
	return privateKey, nil
}

// Generates a JWT to authenticate as the GitHub App. See:
// https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-a-json-web-token-jwt-for-a-github-app
func generateJwt(appId int64, privateKey *rsa.PrivateKey, now time.Time) (string, error) {
	header := `{"typ":"JWT","alg":"RS256"}`
	payload := fmt.Sprintf(
		`{"iat":%d,"exp":%d,"iss":%d}`,
		now.Add(-60*time.Second).Unix(), // Issued 60 seconds in the past
		now.Add(10*time.Minute).Unix(),  // Expires 10 minutes in the future
		appId,
	)

	encoding := base64.RawURLEncoding
	headerPayload := encoding.EncodeToString([]byte(header)) + "." + encoding.EncodeToString([]byte(payload))

	digest := sha256.Sum256([]byte(headerPayload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("failed to sign JWT: %s", err)
	}

	return headerPayload + "." + encoding.EncodeToString(signature), nil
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

func main() {
	setupLogger()
	configureCmds()
	if err := mainCmd.Execute(); err != nil {
		slog.Error(fmt.Sprintf("error executing command: %s", err))
		os.Exit(1)
	}
}
