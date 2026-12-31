package devtools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const (
	githubTriggerRefresh = 30 * 24 * time.Hour
	githubMaxSafeInteger = int64(1)<<53 - 1
)

var githubRateLimitPattern = regexp.MustCompile(`(?i)rate limit`)

// GithubTriggerExecutor handles github.on_repo_event and
// github.watch_pull_request operations.
type GithubTriggerExecutor struct {
	client  *http.Client
	baseURL string
	repo    *providers.TriggerExecutor
	pr      *providers.TriggerExecutor
}

func NewGithubTriggerExecutor() *GithubTriggerExecutor {
	executor := &GithubTriggerExecutor{client: http.DefaultClient, baseURL: githubAPIBaseURL}
	executor.repo = &providers.TriggerExecutor{
		Service:   "github",
		TriggerID: "github.on_repo_event",
		Reconcile: executor.reconcileRepo,
		Receive:   executor.receiveRepo,
	}
	executor.pr = &providers.TriggerExecutor{
		Service:   "github",
		TriggerID: "github.watch_pull_request",
		Reconcile: executor.reconcilePullRequest,
		Read:      executor.readPullRequestListener,
		Receive:   executor.receivePullRequest,
	}
	return executor
}

func (e *GithubTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	if req.TriggerID == "github.watch_pull_request" {
		return e.pr.Execute(ctx, req)
	}
	return e.repo.Execute(ctx, req)
}

func (e *GithubTriggerExecutor) SupportsTriggerOperation(op models.TriggerOperation) bool {
	return e.repo.SupportsTriggerOperation(op) || e.pr.SupportsTriggerOperation(op)
}

type githubRepoConfig struct {
	events      []string
	insecureSsl bool
	owner       string
	repo        string
}

func githubResolveRepoConfig(config map[string]any) githubRepoConfig {
	events, _ := providers.TriggerStringList(config["events"])
	insecureSsl, _ := config["insecureSsl"].(bool)
	owner, _ := config["owner"].(string)
	repo, _ := config["repo"].(string)
	return githubRepoConfig{events: githubDedupeStrings(events), insecureSsl: insecureSsl, owner: owner, repo: repo}
}

func githubDedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func (c githubRepoConfig) endpoint() string {
	return "/repos/" + url.PathEscape(c.owner) + "/" + url.PathEscape(c.repo) + "/hooks"
}

func githubRepoDesired(endpointURL, callbackSecret string, config githubRepoConfig) map[string]any {
	insecure := "0"
	if config.insecureSsl {
		insecure = "1"
	}
	return map[string]any{
		"active": true,
		"config": map[string]any{
			"content_type": "json",
			"insecure_ssl": insecure,
			"secret":       callbackSecret,
			"url":          endpointURL,
		},
		"events": config.events,
		"name":   "web",
	}
}

func (e *GithubTriggerExecutor) reconcileRepo(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	return e.reconcileRepoWithConfig(ctx, req, state, githubResolveRepoConfig(providers.TriggerInputConfig(req)))
}

func (e *GithubTriggerExecutor) reconcileRepoWithConfig(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState, config githubRepoConfig) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "GitHub Integration state is missing.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	now := providers.TriggerNow(req)
	saved := map[string]any{}
	if state.Subscription != nil {
		saved = providers.TriggerCloneMap(state.Subscription)
	}
	save := func(value map[string]any, at time.Time) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, at)
		}
		return nil
	}
	hookID, _ := saved["hookId"].(string)
	if !providers.TriggerReconcileActive(req) {
		if hookID == "" {
			found, err := e.findByURL(ctx, req, config, endpointURL)
			if err != nil {
				return nil, err
			}
			hookID = found
		}
		if hookID != "" {
			_, status, err := e.call(ctx, req, http.MethodDelete, config.endpoint()+"/"+url.PathEscape(hookID), nil, nil)
			if err != nil {
				return nil, err
			}
			if status != http.StatusNotFound {
				if err := githubTriggerSuccess(status, nil, "hook delete"); err != nil {
					return nil, err
				}
			}
		}
		if err := save(map[string]any{}, now.Add(githubTriggerRefresh)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	desired := githubRepoDesired(endpointURL, callbackSecret, config)
	if hookID == "" {
		data, status, err := e.call(ctx, req, http.MethodPost, config.endpoint(), nil, desired)
		if err != nil {
			return nil, err
		}
		switch status {
		case http.StatusCreated:
			hookID, err = githubTriggerHookID(data)
			if err != nil {
				return nil, err
			}
		case http.StatusUnprocessableEntity:
			hookID, err = e.findByURL(ctx, req, config, endpointURL)
			if err != nil {
				return nil, err
			}
			if hookID == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "GitHub rejected the webhook configuration.")
			}
		default:
			if err := githubTriggerSuccess(status, data, "hook create"); err != nil {
				return nil, err
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "GitHub hook create returned unexpected status %d.", status)
		}
	}
	if err := save(map[string]any{"hookId": hookID}, now); err != nil {
		return nil, err
	}
	data, status, err := e.call(ctx, req, http.MethodPatch, config.endpoint()+"/"+url.PathEscape(hookID), nil, desired)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		if err := save(map[string]any{}, now); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "pending"}, nil
	}
	if err := githubTriggerSuccess(status, data, "hook update"); err != nil {
		return nil, err
	}
	if err := save(map[string]any{"hookId": hookID}, now.Add(githubTriggerRefresh)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *GithubTriggerExecutor) findByURL(ctx context.Context, req contract.TriggerExecuteRequest, config githubRepoConfig, endpointURL string) (string, error) {
	for page := 1; page <= 10; page++ {
		query := url.Values{}
		query.Set("page", strconv.Itoa(page))
		query.Set("per_page", "100")
		data, status, err := e.call(ctx, req, http.MethodGet, config.endpoint(), query, nil)
		if err != nil {
			return "", err
		}
		if status == http.StatusNotFound {
			return "", nil
		}
		if err := githubTriggerSuccess(status, data, "hook list"); err != nil {
			return "", err
		}
		hooks, _ := data.([]any)
		for _, item := range hooks {
			record, ok := providers.TriggerMap(item)
			if !ok {
				continue
			}
			hookConfig, _ := providers.TriggerMap(record["config"])
			id, idOK := githubTriggerID(record["id"])
			if hookConfig["url"] == endpointURL && idOK {
				return id, nil
			}
		}
		if len(hooks) < 100 {
			return "", nil
		}
	}
	return "", nil
}

func (e *GithubTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body map[string]any) (any, int, error) {
	token, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "GitHub")
	if err != nil {
		return nil, 0, err
	}
	headers := map[string]string{
		"accept":               "application/vnd.github+json",
		"authorization":        tokenType + " " + token,
		"x-github-api-version": "2022-11-28",
		"user-agent":           providers.ProviderUserAgent,
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, 0, providers.ProviderRedactAll(err, token)
	}
	data, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil && status >= 200 && status < 300 {
		return nil, status, providers.ProviderRedactAll(parseErr, token)
	}
	return data, status, nil
}

func githubTriggerSuccess(status int, data any, operation string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	if record, ok := providers.TriggerMap(data); ok && status == http.StatusForbidden {
		if message, ok := record["message"].(string); ok && githubRateLimitPattern.MatchString(message) {
			return contract.Errorf(contract.ErrProviderRequest, "GitHub %s was rate limited.", operation)
		}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "GitHub %s rejected the Connection.", operation)
	}
	if status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "GitHub %s rejected the subscription.", operation)
	}
	return contract.Errorf(contract.ErrProviderRequest, "GitHub %s failed with status %d.", operation, status)
}

func githubTriggerHookID(data any) (string, error) {
	record, ok := providers.TriggerMap(data)
	id, idOK := githubTriggerID(record["id"])
	if !ok || !idOK {
		return "", contract.Errorf(contract.ErrProviderRequest, "GitHub hook response is missing its ID.")
	}
	return id, nil
}

func githubTriggerID(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return "", false
		}
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case int:
		return strconv.Itoa(typed), true
	}
	return "", false
}

func (e *GithubTriggerExecutor) receiveRepo(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	signature := providers.TriggerInputHeader(req, "x-hub-signature-256")
	if !strings.HasPrefix(signature, "sha256=") ||
		callbackSecret == "" ||
		!providers.TriggerVerifyHMAC(providers.TriggerInputRawBody(req), signature[7:], callbackSecret, false) {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	event := strings.TrimSpace(providers.TriggerInputHeader(req, "x-github-event"))
	if event == "" {
		return providers.TriggerReceiveIgnored("GitHub event header is missing."), nil
	}
	if event == "ping" {
		return providers.TriggerReceiveIgnored("GitHub ping handshake."), nil
	}
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["events"])
	if !providers.TriggerContainsString(events, "*") && !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("GitHub event is not subscribed."), nil
	}
	deliveryID := providers.TriggerInputHeader(req, "x-github-delivery")
	payload, _ := providers.TriggerMap(req.Input["payload"])
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"body":       payload,
		"deliveryId": deliveryID,
		"event":      event,
	}), nil
}

// githubHookConfig is the fixed webhook subscription used by the pull request
// watcher on top of the repository event trigger.
func githubPullRequestRepoConfig(config map[string]any) githubRepoConfig {
	owner, _ := config["owner"].(string)
	repo, _ := config["repo"].(string)
	return githubRepoConfig{events: []string{"pull_request"}, owner: owner, repo: repo}
}

func githubWithConfig(req contract.TriggerExecuteRequest, config map[string]any) contract.TriggerExecuteRequest {
	input := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		input[key] = value
	}
	input["config"] = config
	req.Input = input
	return req
}

func (e *GithubTriggerExecutor) reconcilePullRequest(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "GitHub listener state is missing.")
	}
	config := providers.TriggerInputConfig(req)
	if providers.TriggerReconcileActive(req) && state.Checkpoint == nil {
		_, version, err := e.readPullRequest(ctx, req, config)
		if err != nil {
			return nil, err
		}
		if state.SaveCheckpoint != nil {
			if err := state.SaveCheckpoint(map[string]any{"version": version, "sequence": 0}); err != nil {
				return nil, err
			}
		}
	}
	repoConfig := githubPullRequestRepoConfig(config)
	windowConfig := map[string]any{
		"owner":       repoConfig.owner,
		"repo":        repoConfig.repo,
		"events":      []any{"pull_request"},
		"insecureSsl": false,
	}
	return e.reconcileRepoWithConfig(ctx, githubWithConfig(req, windowConfig), state, repoConfig)
}

func (e *GithubTriggerExecutor) receivePullRequest(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	config := providers.TriggerInputConfig(req)
	repoConfig := githubPullRequestRepoConfig(config)
	windowConfig := map[string]any{
		"owner":       repoConfig.owner,
		"repo":        repoConfig.repo,
		"events":      []any{"pull_request"},
		"insecureSsl": false,
	}
	received, err := e.receiveRepo(ctx, githubWithConfig(req, windowConfig), state)
	if err != nil {
		return nil, err
	}
	record, _ := received.(map[string]any)
	if record["outcome"] != "event" {
		return received, nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	number, numberOK := githubPullRequestNumber(config["number"])
	payloadNumber, payloadOK := githubPullRequestNumber(payload["number"])
	if !ok || !numberOK || !payloadOK || payloadNumber != number {
		return providers.TriggerReceiveIgnored("Different pull request."), nil
	}
	return map[string]any{"outcome": "wake"}, nil
}

func (e *GithubTriggerExecutor) readPullRequestListener(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	checkpoint, ok := providers.TriggerMap(req.Input["checkpoint"])
	version, versionOK := checkpoint["version"].(string)
	sequence, sequenceOK := githubPullRequestNumber(checkpoint["sequence"])
	if !ok || !versionOK || version == "" || !sequenceOK || sequence < 0 || sequence >= githubMaxSafeInteger {
		return nil, contract.Errorf(contract.ErrInvalidInput, "GitHub listener checkpoint is invalid.")
	}
	config := providers.TriggerInputConfig(req)
	current, currentVersion, err := e.readPullRequest(ctx, req, config)
	if err != nil {
		return nil, err
	}
	if currentVersion == version {
		return map[string]any{
			"checkpoint": checkpoint,
			"dedupeKey":  version,
			"hasMore":    false,
			"outputs":    nil,
		}, nil
	}
	next := sequence + 1
	return map[string]any{
		"checkpoint": map[string]any{"version": currentVersion, "sequence": next},
		"dedupeKey":  strconv.FormatInt(next, 10) + ":" + currentVersion,
		"hasMore":    false,
		"outputs":    current,
	}, nil
}

// readPullRequest reads one pull request and returns its projected outputs and
// a version digest of that projection.
func (e *GithubTriggerExecutor) readPullRequest(ctx context.Context, req contract.TriggerExecuteRequest, config map[string]any) (map[string]any, string, error) {
	owner, _ := config["owner"].(string)
	repo, _ := config["repo"].(string)
	number, ok := githubPullRequestNumber(config["number"])
	if owner == "" || repo == "" || !ok || number < 1 {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "GitHub pull request configuration is invalid.")
	}
	path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/pulls/" + strconv.FormatInt(number, 10)
	data, status, err := e.call(ctx, req, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, "", err
	}
	value, _ := providers.TriggerMap(data)
	if status == http.StatusTooManyRequests ||
		(status == http.StatusForbidden && githubRateLimitPattern.MatchString(providers.ProviderOptionalString(value, "message"))) {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "GitHub pull request checks were rate limited.")
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, "", contract.Errorf(contract.ErrTriggerConnectionError, "GitHub pull request access requires authorization.")
	}
	if status == http.StatusNotFound {
		return nil, "", contract.Errorf(contract.ErrInvalidInput, "The pull request is unavailable; it may no longer be accessible.")
	}
	if status != http.StatusOK {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "GitHub pull request check failed with status %d.", status)
	}
	id, idOK := githubPullRequestNumber(value["id"])
	valueNumber, _ := githubPullRequestNumber(value["number"])
	title, titleOK := value["title"].(string)
	htmlURL, urlOK := value["html_url"].(string)
	state, stateOK := value["state"].(string)
	draft, draftOK := value["draft"].(bool)
	merged, mergedOK := value["merged"].(bool)
	updatedAt, updatedOK := value["updated_at"].(string)
	head, headOK := providers.TriggerMap(value["head"])
	base, baseOK := providers.TriggerMap(value["base"])
	headSHA, headSHAOK := head["sha"].(string)
	baseSHA, baseSHAOK := base["sha"].(string)
	if !idOK || id < 0 || valueNumber != number || !titleOK || !urlOK || !stateOK || (state != "open" && state != "closed") ||
		!draftOK || !mergedOK || !updatedOK || !githubValidDate(updatedAt) ||
		!headOK || !headSHAOK || !baseOK || !baseSHAOK {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "GitHub returned an invalid pull request.")
	}
	pullRequest := map[string]any{
		"id":        id,
		"number":    number,
		"title":     title,
		"url":       htmlURL,
		"state":     state,
		"draft":     draft,
		"merged":    merged,
		"updatedAt": updatedAt,
		"headSha":   headSHA,
		"baseSha":   baseSHA,
	}
	canonical, encodeErr := githubCanonicalJSON(pullRequest)
	if encodeErr != nil {
		return nil, "", contract.Errorf(contract.ErrProviderRequest, "GitHub returned an invalid pull request.")
	}
	sum := sha256.Sum256(canonical)
	outputs := map[string]any{"pullRequest": pullRequest, "version": "sha256:" + hex.EncodeToString(sum[:])}
	return outputs, outputs["version"].(string), nil
}

func githubPullRequestNumber(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if typed < -float64(githubMaxSafeInteger) || typed > float64(githubMaxSafeInteger) || typed != float64(int64(typed)) {
			return 0, false
		}
		return int64(typed), true
	case int64:
		return typed, typed >= -githubMaxSafeInteger && typed <= githubMaxSafeInteger
	case int:
		n := int64(typed)
		return n, n >= -githubMaxSafeInteger && n <= githubMaxSafeInteger
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < -githubMaxSafeInteger || parsed > githubMaxSafeInteger {
			return 0, false
		}
		return parsed, true
	}
	return 0, false
}

func githubValidDate(value string) bool {
	if value == "" {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return true
	}
	_, err := time.Parse("2006-01-02T15:04:05Z0700", value)
	return err == nil
}

// githubCanonicalJSON encodes JSON with sorted object keys, matching the
// reference canonicalJsonBytes used for the pull request version digest.
func githubCanonicalJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}
