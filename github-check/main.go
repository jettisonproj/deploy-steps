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
	GITHUB_API_URL     = "https://api.github.com"
	GITHUB_API_VERSION = "2022-11-28"
	GITEA_API_VERSION  = "/api/v1"
	API_TIMEOUT        = 30 * time.Second
)

var (
	mainCmd = &cobra.Command{
		Use:   "github-check",
		Short: "Start or complete a GitHub check run or a Gitea commit status",
		Long:  `Starts or completes a GitHub check run or a Gitea commit status for an Argo workflow`,
		RunE:  handleMainCmd,
	}
	githubStartCmd = &cobra.Command{
		Use:   "github-start",
		Short: "Start a GitHub check run",
		Long: `Starts a GitHub check run for a commit.
The id of the check run is written to the output file, so it can be completed later`,
		RunE: handleGithubStartCmd,
	}
	githubCompleteCmd = &cobra.Command{
		Use:   "github-complete",
		Short: "Complete a GitHub check run",
		Long: `Completes a GitHub check run.
The conclusion of the check run is based on the workflow status`,
		RunE: handleGithubCompleteCmd,
	}
	giteaStartCmd = &cobra.Command{
		Use:   "gitea-start",
		Short: "Start a Gitea commit status",
		Long:  `Starts a pending Gitea commit status`,
		RunE:  handleGiteaStartCmd,
	}
	giteaCompleteCmd = &cobra.Command{
		Use:   "gitea-complete",
		Short: "Complete a Gitea commit status",
		Long: `Completes a Gitea commit status.
The state of the commit status is based on the workflow status`,
		RunE: handleGiteaCompleteCmd,
	}
)

// Returns the installation id for a repo, which can then be used
// to fetch an access token
type installationResponse struct {
	Id int64 `json:"id"`
}

type accessTokenResponse struct {
	Token string `json:"token"`
}

type createCheckRunRequest struct {
	Name       string         `json:"name"`
	HeadSha    string         `json:"head_sha"`
	DetailsUrl string         `json:"details_url"`
	Status     string         `json:"status"`
	Output     checkRunOutput `json:"output"`
}

type checkRunResponse struct {
	Id int64 `json:"id"`
}

type checkRunOutput struct {
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

type updateCheckRunRequest struct {
	Conclusion string         `json:"conclusion"`
	Output     checkRunOutput `json:"output"`
}

type commitStatusRequest struct {
	State       string `json:"state"`
	Context     string `json:"context"`
	TargetUrl   string `json:"target_url"`
	Description string `json:"description"`
}

func configureCmds() {
	githubStartFlags := githubStartCmd.Flags()

	githubStartFlags.Int64("app-id", 0, "the GitHub App ID")
	githubStartCmd.MarkFlagRequired("app-id")

	githubStartFlags.String("key-path", "", "the path to the private key of the GitHub App")
	githubStartCmd.MarkFlagRequired("key-path")

	githubStartFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	githubStartCmd.MarkFlagRequired("repo-short")

	githubStartFlags.String("details-url", "", "the url to the Workflow UI")
	githubStartCmd.MarkFlagRequired("details-url")

	githubStartFlags.String("event-type", "", "the event type. Used in the GitHub check description")
	githubStartCmd.MarkFlagRequired("event-type")

	githubStartFlags.String("head-sha", "", "the head commit sha")
	githubStartCmd.MarkFlagRequired("head-sha")

	githubStartFlags.String("output-file", "", "the output file to contain the id of the started GitHub check run")
	githubStartCmd.MarkFlagRequired("output-file")

	githubCompleteFlags := githubCompleteCmd.Flags()

	githubCompleteFlags.Int64("app-id", 0, "the GitHub App ID")
	githubCompleteCmd.MarkFlagRequired("app-id")

	githubCompleteFlags.String("key-path", "", "the path to the private key of the GitHub App")
	githubCompleteCmd.MarkFlagRequired("key-path")

	githubCompleteFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	githubCompleteCmd.MarkFlagRequired("repo-short")

	githubCompleteFlags.String("details-url", "", "the url to the Workflow UI")
	githubCompleteCmd.MarkFlagRequired("details-url")

	githubCompleteFlags.String("event-type", "", "the event type. Used in the GitHub check description")
	githubCompleteCmd.MarkFlagRequired("event-type")

	githubCompleteFlags.Int64("check-run-id", 0, "the id of the check run to complete")
	githubCompleteCmd.MarkFlagRequired("check-run-id")

	githubCompleteFlags.String("workflow-status", "", "the completion status of the workflow (Succeeded, Failed, or Error)")
	githubCompleteCmd.MarkFlagRequired("workflow-status")

	giteaStartFlags := giteaStartCmd.Flags()

	giteaStartFlags.String("gitea-base-url", "", `the Gitea base url. e.g. "http://gitea:3000"`)
	giteaStartCmd.MarkFlagRequired("gitea-base-url")

	giteaStartFlags.String("config-path", "", "the path to the config.json of the Gitea user, with its API token")
	giteaStartCmd.MarkFlagRequired("config-path")

	giteaStartFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	giteaStartCmd.MarkFlagRequired("repo-short")

	giteaStartFlags.String("details-url", "", "the url to the Workflow UI")
	giteaStartCmd.MarkFlagRequired("details-url")

	giteaStartFlags.String("event-type", "", "the event type. Used in the Gitea commit status context")
	giteaStartCmd.MarkFlagRequired("event-type")

	giteaStartFlags.String("head-sha", "", "the head commit sha")
	giteaStartCmd.MarkFlagRequired("head-sha")

	giteaCompleteFlags := giteaCompleteCmd.Flags()

	giteaCompleteFlags.String("gitea-base-url", "", `the Gitea base url. e.g. "http://gitea:3000"`)
	giteaCompleteCmd.MarkFlagRequired("gitea-base-url")

	giteaCompleteFlags.String("config-path", "", "the path to the config.json of the Gitea user, with its API token")
	giteaCompleteCmd.MarkFlagRequired("config-path")

	giteaCompleteFlags.String("repo-short", "", `the "org/name" portion of the repo url. e.g. "osoriano/deploy-steps"`)
	giteaCompleteCmd.MarkFlagRequired("repo-short")

	giteaCompleteFlags.String("details-url", "", "the url to the Workflow UI")
	giteaCompleteCmd.MarkFlagRequired("details-url")

	giteaCompleteFlags.String("event-type", "", "the event type. Used in the Gitea commit status context")
	giteaCompleteCmd.MarkFlagRequired("event-type")

	giteaCompleteFlags.String("head-sha", "", "the commit sha of the commit status to complete")
	giteaCompleteCmd.MarkFlagRequired("head-sha")

	giteaCompleteFlags.String("workflow-status", "", "the completion status of the workflow (Succeeded, Failed, or Error)")
	giteaCompleteCmd.MarkFlagRequired("workflow-status")

	mainCmd.AddCommand(githubStartCmd, githubCompleteCmd, giteaStartCmd, giteaCompleteCmd)
}

func handleMainCmd(cmd *cobra.Command, args []string) error {
	return fmt.Errorf("must specify a subcommand")
}

func handleGithubStartCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	githubStartFlags := cmd.Flags()

	appId, err := githubStartFlags.GetInt64("app-id")
	if err != nil {
		return fmt.Errorf("error processing github-start app-id flag: %s", err)
	}

	keyPath, err := githubStartFlags.GetString("key-path")
	if err != nil {
		return fmt.Errorf("error processing github-start key-path flag: %s", err)
	}

	repoShort, err := githubStartFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing github-start repo-short flag: %s", err)
	}

	detailsUrl, err := githubStartFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing github-start details-url flag: %s", err)
	}

	eventType, err := githubStartFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing github-start event-type flag: %s", err)
	}

	headSha, err := githubStartFlags.GetString("head-sha")
	if err != nil {
		return fmt.Errorf("error processing github-start head-sha flag: %s", err)
	}

	outputFile, err := githubStartFlags.GetString("output-file")
	if err != nil {
		return fmt.Errorf("error processing github-start output-file flag: %s", err)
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
	createCheckRunReq := &createCheckRunRequest{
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
	var checkRun checkRunResponse
	err = sendGitHubRequest(
		http.MethodPost,
		fmt.Sprintf("/repos/%s/check-runs", repoShort),
		accessToken,
		createCheckRunReq,
		&checkRun,
	)
	if err != nil {
		return fmt.Errorf("error starting GitHub check run for %s: %s", repoShort, err)
	}
	if checkRun.Id == 0 {
		return fmt.Errorf("error starting GitHub check run: no check run id found for %s", repoShort)
	}

	slog.Info(fmt.Sprintf("Started GitHub check run with id %d for repo %s", checkRun.Id, repoShort))

	// Write the check run id so it can be completed later
	err = os.WriteFile(outputFile, fmt.Appendf(nil, "%d\n", checkRun.Id), 0644)
	if err != nil {
		return fmt.Errorf("error writing check run id: %s", err)
	}

	return nil
}

func handleGithubCompleteCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	githubCompleteFlags := cmd.Flags()

	appId, err := githubCompleteFlags.GetInt64("app-id")
	if err != nil {
		return fmt.Errorf("error processing github-complete app-id flag: %s", err)
	}

	keyPath, err := githubCompleteFlags.GetString("key-path")
	if err != nil {
		return fmt.Errorf("error processing github-complete key-path flag: %s", err)
	}

	repoShort, err := githubCompleteFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing github-complete repo-short flag: %s", err)
	}

	detailsUrl, err := githubCompleteFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing github-complete details-url flag: %s", err)
	}

	eventType, err := githubCompleteFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing github-complete event-type flag: %s", err)
	}

	checkRunId, err := githubCompleteFlags.GetInt64("check-run-id")
	if err != nil {
		return fmt.Errorf("error processing github-complete check-run-id flag: %s", err)
	}

	workflowStatus, err := githubCompleteFlags.GetString("workflow-status")
	if err != nil {
		return fmt.Errorf("error processing github-complete workflow-status flag: %s", err)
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
	conclusion, err := getConclusion(workflowStatus)
	if err != nil {
		return err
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
		return fmt.Errorf("error completing GitHub check run for repo %s: %s", repoShort, err)
	}
	slog.Info(fmt.Sprintf("Completed GitHub check run with conclusion %s for repo %s", conclusion, repoShort))

	return nil
}

func handleGiteaStartCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	startFlags := cmd.Flags()

	giteaBaseUrl, err := startFlags.GetString("gitea-base-url")
	if err != nil {
		return fmt.Errorf("error processing gitea-start gitea-base-url flag: %s", err)
	}

	configPath, err := startFlags.GetString("config-path")
	if err != nil {
		return fmt.Errorf("error processing gitea-start config-path flag: %s", err)
	}

	repoShort, err := startFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing gitea-start repo-short flag: %s", err)
	}

	detailsUrl, err := startFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing gitea-start details-url flag: %s", err)
	}

	eventType, err := startFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing gitea-start event-type flag: %s", err)
	}

	headSha, err := startFlags.GetString("head-sha")
	if err != nil {
		return fmt.Errorf("error processing gitea-start head-sha flag: %s", err)
	}

	// Done parsing flags. Silence usage when the next error is encountered
	cmd.SilenceUsage = true

	// Print command flags
	slog.Debug("Starting commit status with params:")
	slog.Debug(fmt.Sprintf("- giteaBaseUrl: %s", giteaBaseUrl))
	slog.Debug(fmt.Sprintf("- configPath: %s", configPath))
	slog.Debug(fmt.Sprintf("- repoShort: %s", repoShort))
	slog.Debug(fmt.Sprintf("- detailsUrl: %s", detailsUrl))
	slog.Debug(fmt.Sprintf("- eventType: %s", eventType))
	slog.Debug(fmt.Sprintf("- headSha: %s", headSha))

	slog.Info("Reading Gitea API token")
	token, err := getGiteaToken(configPath)
	if err != nil {
		return err
	}

	slog.Info("Starting Gitea commit status")
	request := &commitStatusRequest{
		State:       "pending",
		Context:     fmt.Sprintf("Jettison %s Flow", eventType),
		TargetUrl:   detailsUrl,
		Description: fmt.Sprintf("Running the %s flow in an Argo workflow", eventType),
	}
	err = sendGiteaRequest(
		giteaBaseUrl,
		http.MethodPost,
		fmt.Sprintf("/repos/%s/statuses/%s", repoShort, headSha),
		token,
		request,
	)
	if err != nil {
		return fmt.Errorf("error starting Gitea commit status for %s: %s", repoShort, err)
	}

	slog.Info(fmt.Sprintf("Started Gitea commit status for commit %s of repo %s", headSha, repoShort))

	return nil
}

func handleGiteaCompleteCmd(cmd *cobra.Command, args []string) error {
	// Parse command flags
	completeFlags := cmd.Flags()

	giteaBaseUrl, err := completeFlags.GetString("gitea-base-url")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete gitea-base-url flag: %s", err)
	}

	configPath, err := completeFlags.GetString("config-path")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete config-path flag: %s", err)
	}

	repoShort, err := completeFlags.GetString("repo-short")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete repo-short flag: %s", err)
	}

	detailsUrl, err := completeFlags.GetString("details-url")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete details-url flag: %s", err)
	}

	eventType, err := completeFlags.GetString("event-type")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete event-type flag: %s", err)
	}

	headSha, err := completeFlags.GetString("head-sha")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete head-sha flag: %s", err)
	}

	workflowStatus, err := completeFlags.GetString("workflow-status")
	if err != nil {
		return fmt.Errorf("error processing gitea-complete workflow-status flag: %s", err)
	}

	// Done parsing flags. Silence usage when the next error is encountered
	cmd.SilenceUsage = true

	// Print command flags
	slog.Debug("Completing commit status with params:")
	slog.Debug(fmt.Sprintf("- giteaBaseUrl: %s", giteaBaseUrl))
	slog.Debug(fmt.Sprintf("- configPath: %s", configPath))
	slog.Debug(fmt.Sprintf("- repoShort: %s", repoShort))
	slog.Debug(fmt.Sprintf("- detailsUrl: %s", detailsUrl))
	slog.Debug(fmt.Sprintf("- eventType: %s", eventType))
	slog.Debug(fmt.Sprintf("- headSha: %s", headSha))
	slog.Debug(fmt.Sprintf("- workflowStatus: %s", workflowStatus))

	slog.Info("Determining final status")
	state, err := getConclusion(workflowStatus)
	if err != nil {
		return err
	}

	slog.Info("Reading Gitea API token")
	token, err := getGiteaToken(configPath)
	if err != nil {
		return err
	}

	slog.Info("Completing Gitea commit status")
	request := &commitStatusRequest{
		State:       state,
		Context:     fmt.Sprintf("Jettison %s Flow", eventType),
		TargetUrl:   detailsUrl,
		Description: fmt.Sprintf("The %s flow completed with status %s", eventType, workflowStatus),
	}
	err = sendGiteaRequest(
		giteaBaseUrl,
		http.MethodPost,
		fmt.Sprintf("/repos/%s/statuses/%s", repoShort, headSha),
		token,
		request,
	)
	if err != nil {
		return fmt.Errorf("error completing Gitea commit status for repo %s: %s", repoShort, err)
	}
	slog.Info(fmt.Sprintf("Completed Gitea commit status with state %s for repo %s", state, repoShort))

	return nil
}

// Generates a GitHub Installation Access Token. See:
// https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app
func getInstallationAccessToken(appId int64, keyPath string, repoShort string) (string, error) {
	privateKey, err := getPrivateKey(keyPath)
	if err != nil {
		return "", err
	}

	jwt, err := generateJwt(appId, privateKey, time.Now())
	if err != nil {
		return "", err
	}

	var installation installationResponse
	err = sendGitHubRequest(
		http.MethodGet,
		fmt.Sprintf("/repos/%s/installation", repoShort),
		jwt,
		nil, // body
		&installation)
	if err != nil {
		return "", fmt.Errorf("failed to get installation id: %s", err)
	}
	if installation.Id == 0 {
		return "", fmt.Errorf("no installation id found for %s", repoShort)
	}

	var accessToken accessTokenResponse
	err = sendGitHubRequest(
		http.MethodPost,
		fmt.Sprintf("/app/installations/%d/access_tokens", installation.Id),
		jwt,
		nil, // body
		&accessToken,
	)
	if err != nil {
		return "", fmt.Errorf("failed to get access token: %s", err)
	}
	if accessToken.Token == "" {
		return "", fmt.Errorf("no access token found for %s", repoShort)
	}
	return accessToken.Token, nil
}

// Sends a GitHub API request. The request body and response are optional
func sendGitHubRequest(method string, path string, token string, requestBody any, response any) error {
	githubHeaders := map[string]string{
		"Accept":               "application/vnd.github+json",
		"Authorization":        "Bearer " + token,
		"X-GitHub-Api-Version": GITHUB_API_VERSION,
	}
	githubUrl := fmt.Sprintf("%s%s", GITHUB_API_URL, path)

	return sendRequest(method, githubUrl, githubHeaders, requestBody, response)
}

// Sends a Gitea API request. See:
// https://docs.gitea.com/api/1.24/#tag/repository/operation/repoCreateStatus
func sendGiteaRequest(giteaBaseUrl string, method string, path string, token string, requestBody any) error {
	giteaHeaders := map[string]string{
		"Accept":        "application/json",
		"Authorization": "token " + token,
	}
	giteaUrl := fmt.Sprintf("%s%s%s", giteaBaseUrl, GITEA_API_VERSION, path)
	return sendRequest(method, giteaUrl, giteaHeaders, requestBody, nil)
}

func sendRequest(method string, url string, headers map[string]string, requestBody any, response any) error {
	var body io.Reader
	if requestBody != nil {
		requestBytes, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("failed to encode request for %s %s: %s", method, url, err)
		}
		body = bytes.NewReader(requestBytes)
	}

	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return fmt.Errorf("failed to create request for %s %s: %s", method, url, err)
	}

	for headerKey, headerValue := range headers {
		req.Header.Set(headerKey, headerValue)
	}
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	httpClient := &http.Client{Timeout: API_TIMEOUT}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %s", err)
	}
	defer resp.Body.Close()

	responseBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response for %s %s: %s", method, url, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s returned status %s: %s", method, url, resp.Status, responseBytes)
	}

	if response != nil {
		if err := json.Unmarshal(responseBytes, response); err != nil {
			return fmt.Errorf("failed to decode response for %s %s: %s", method, url, err)
		}
	}
	return nil
}

// Read an RSA private key from a PEM file. GitHub generates keys in the
// PKCS#1 format, but PKCS#8 is also supported
func getPrivateKey(keyPath string) (*rsa.PrivateKey, error) {
	privateKeyBytes, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read key %s: %s", keyPath, err)
	}

	firstPrivateKeyBlock, _ := pem.Decode(privateKeyBytes)
	if firstPrivateKeyBlock == nil {
		return nil, fmt.Errorf("failed to decode key: %s", keyPath)
	}

	if firstPrivateKeyBlock.Type == "RSA PRIVATE KEY" {
		privateKey, err := x509.ParsePKCS1PrivateKey(firstPrivateKeyBlock.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse key %s: %s", keyPath, err)
		}
		return privateKey, nil
	}

	parsedPrivateKey, err := x509.ParsePKCS8PrivateKey(firstPrivateKeyBlock.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key %s: %s", keyPath, err)
	}
	privateKey, ok := parsedPrivateKey.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("key %s is not an RSA key", keyPath)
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

type giteaConfig struct {
	// Only the token is needed here, but other fields
	// such as username and email are available
	Token string `json:"token"`
}

// Reads the API token of the Gitea user using its config.json
func getGiteaToken(configPath string) (string, error) {
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		return "", fmt.Errorf("failed to read config %s: %s", configPath, err)
	}
	var config giteaConfig
	if err := json.Unmarshal(configBytes, &config); err != nil {
		return "", fmt.Errorf("failed to parse config %s: %s", configPath, err)
	}
	if config.Token == "" {
		return "", fmt.Errorf("empty token in config %s", configPath)
	}
	return config.Token, nil
}

// Maps the workflow status to the conclusion of a GitHub check run. Gitea
// commit statuses use the same values for their state
func getConclusion(workflowStatus string) (string, error) {
	switch workflowStatus {
	case "Succeeded":
		return "success", nil
	case "Failed", "Error":
		return "failure", nil
	default:
		return "", fmt.Errorf("unknown workflow status to handle: %s", workflowStatus)
	}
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
