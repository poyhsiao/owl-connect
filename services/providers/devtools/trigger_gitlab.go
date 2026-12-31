package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const gitlabTriggerRefresh = 30 * 24 * time.Hour

var gitlabEventNames = map[string]string{
	"Push Hook":                  "push",
	"Tag Push Hook":              "tag_push",
	"Issue Hook":                 "issues",
	"Confidential Issue Hook":    "confidential_issues",
	"Note Hook":                  "note",
	"Confidential Note Hook":     "confidential_note",
	"Merge Request Hook":         "merge_requests",
	"Job Hook":                   "job",
	"Pipeline Hook":              "pipeline",
	"Wiki Page Hook":             "wiki_page",
	"Deployment Hook":            "deployment",
	"Feature Flag Hook":          "feature_flag",
	"Release Hook":               "releases",
	"Milestone Hook":             "milestone",
	"Emoji Hook":                 "emoji",
	"Resource Access Token Hook": "resource_access_token",
	"Resource Deploy Token Hook": "resource_deploy_token",
}

var gitlabTriggerEvents = []string{
	"push", "tag_push", "issues", "confidential_issues", "note", "confidential_note",
	"merge_requests", "job", "pipeline", "wiki_page", "deployment", "feature_flag",
	"releases", "milestone", "emoji", "resource_access_token", "resource_deploy_token",
}

// GitlabTriggerExecutor handles gitlab.on_project_event operations.
type GitlabTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewGitlabTriggerExecutor() *GitlabTriggerExecutor {
	executor := &GitlabTriggerExecutor{client: http.DefaultClient, baseURL: gitlabAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "gitlab",
		TriggerID: "gitlab.on_project_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *GitlabTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type gitlabTriggerConfig struct {
	events           []string
	insecureSsl      bool
	project          string
	pushBranchFilter string
}

func gitlabResolveConfig(config map[string]any) gitlabTriggerConfig {
	events, _ := providers.TriggerStringList(config["events"])
	insecureSsl, _ := config["insecureSsl"].(bool)
	project, _ := config["project"].(string)
	pushBranchFilter, _ := config["pushBranchFilter"].(string)
	return gitlabTriggerConfig{events: events, insecureSsl: insecureSsl, project: project, pushBranchFilter: pushBranchFilter}
}

func (c gitlabTriggerConfig) endpoint() string {
	return "/projects/" + url.PathEscape(c.project) + "/hooks"
}

func (c gitlabTriggerConfig) desired(endpointURL, callbackSecret string) map[string]any {
	name := endpointURL
	if index := strings.LastIndex(endpointURL, "/"); index >= 0 {
		name = endpointURL[index+1:]
	}
	body := map[string]any{
		"branch_filter_strategy":    "wildcard",
		"description":               "Managed by Open Flow.",
		"enable_ssl_verification":   !c.insecureSsl,
		"name":                      "Open Flow " + name,
		"push_events_branch_filter": c.pushBranchFilter,
		"url":                       endpointURL,
		"token":                     callbackSecret,
	}
	for _, event := range gitlabTriggerEvents {
		body[event+"_events"] = providers.TriggerContainsString(c.events, event)
	}
	return body
}

func (e *GitlabTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "GitLab Integration state is missing.")
	}
	config := gitlabResolveConfig(providers.TriggerInputConfig(req))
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
	known, _ := saved["hookId"].(string)
	if !providers.TriggerReconcileActive(req) {
		ids := []string{}
		if known == "" {
			matches, err := e.findByURL(ctx, req, config, endpointURL)
			if err != nil {
				return nil, err
			}
			ids = matches
		} else {
			ids = []string{known}
		}
		for _, id := range ids {
			if err := e.remove(ctx, req, config, id); err != nil {
				return nil, err
			}
		}
		if err := save(map[string]any{}, now.Add(gitlabTriggerRefresh)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	matches, err := e.findByURL(ctx, req, config, endpointURL)
	if err != nil {
		return nil, err
	}
	if matches == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The GitLab project does not exist or is not visible.")
	}
	hookID := known
	if hookID == "" && len(matches) > 0 {
		hookID = matches[0]
	}
	if hookID == "" {
		data, status, err := e.call(ctx, req, http.MethodPost, config.endpoint(), nil, config.desired(endpointURL, callbackSecret))
		if err != nil {
			return nil, err
		}
		if err := gitlabTriggerSuccess(status, "hook create"); err != nil {
			return nil, err
		}
		hookID, err = gitlabTriggerHookID(data)
		if err != nil {
			return nil, err
		}
	} else {
		_, status, err := e.call(ctx, req, http.MethodPut, config.endpoint()+"/"+url.PathEscape(hookID), nil, config.desired(endpointURL, callbackSecret))
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			if err := save(map[string]any{}, now); err != nil {
				return nil, err
			}
			return map[string]any{"outcome": "pending"}, nil
		}
		if err := gitlabTriggerSuccess(status, "hook update"); err != nil {
			return nil, err
		}
	}
	for _, duplicate := range matches {
		if duplicate == hookID {
			continue
		}
		if err := e.remove(ctx, req, config, duplicate); err != nil {
			return nil, err
		}
	}
	if err := save(map[string]any{"hookId": hookID}, now.Add(gitlabTriggerRefresh)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

// findByURL lists the project's hooks and returns the ids whose URL matches the
// subscription callback; a missing project (404) returns nil, not an error.
func (e *GitlabTriggerExecutor) findByURL(ctx context.Context, req contract.TriggerExecuteRequest, config gitlabTriggerConfig, endpointURL string) ([]string, error) {
	// A non-nil empty slice means the project exists but has no match; nil
	// means the project itself is not visible (404).
	matches := []string{}
	for page := 1; page <= 10; page++ {
		query := url.Values{}
		query.Set("page", strconv.Itoa(page))
		query.Set("per_page", "100")
		data, status, err := e.call(ctx, req, http.MethodGet, config.endpoint(), query, nil)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			return nil, nil
		}
		if err := gitlabTriggerSuccess(status, "hook list"); err != nil {
			return nil, err
		}
		hooks, _ := data.([]any)
		for _, item := range hooks {
			record, ok := providers.TriggerMap(item)
			if !ok {
				continue
			}
			hookURL, _ := record["url"].(string)
			id, idOK := gitlabTriggerID(record["id"])
			if hookURL == endpointURL && idOK {
				matches = append(matches, id)
			}
		}
		if len(hooks) < 100 {
			break
		}
	}
	return matches, nil
}

func (e *GitlabTriggerExecutor) remove(ctx context.Context, req contract.TriggerExecuteRequest, config gitlabTriggerConfig, hookID string) error {
	_, status, err := e.call(ctx, req, http.MethodDelete, config.endpoint()+"/"+url.PathEscape(hookID), nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	return gitlabTriggerSuccess(status, "hook delete")
}

func (e *GitlabTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body map[string]any) (any, int, error) {
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "GitLab")
	if err != nil {
		return nil, 0, err
	}
	base := e.baseURL
	if custom := strings.TrimSpace(oauthValues["baseUrl"]); custom != "" {
		base = strings.TrimRight(custom, "/") + "/api/v4"
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(base, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, 0, providers.ProviderRedactAll(err, secret)
	}
	data, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil && status >= 200 && status < 300 {
		return nil, status, providers.ProviderRedactAll(parseErr, secret)
	}
	return data, status, nil
}

func gitlabTriggerSuccess(status int, operation string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "GitLab %s rejected the Connection.", operation)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "GitLab %s rejected the subscription.", operation)
	}
	return contract.Errorf(contract.ErrProviderRequest, "GitLab %s failed with status %d.", operation, status)
}

func gitlabTriggerHookID(data any) (string, error) {
	record, ok := providers.TriggerMap(data)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "GitLab hook response is missing its ID.")
	}
	id, ok := gitlabTriggerID(record["id"])
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "GitLab hook response is missing its ID.")
	}
	return id, nil
}

func gitlabTriggerID(value any) (string, bool) {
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

func (e *GitlabTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	if !providers.TriggerSameSecret(providers.TriggerInputHeader(req, "x-gitlab-token"), callbackSecret) || callbackSecret == "" {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	gitlabEvent := strings.TrimSpace(providers.TriggerInputHeader(req, "x-gitlab-event"))
	if gitlabEvent == "" {
		return providers.TriggerReceiveIgnored("GitLab event header is missing."), nil
	}
	event, known := gitlabEventNames[gitlabEvent]
	if !known {
		return providers.TriggerReceiveIgnored("GitLab event header is unknown."), nil
	}
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["events"])
	if !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("GitLab event is not subscribed."), nil
	}
	deliveryID := providers.TriggerInputHeader(req, "idempotency-key")
	payload, _ := providers.TriggerMap(req.Input["payload"])
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"body":        payload,
		"deliveryId":  deliveryID,
		"event":       event,
		"gitlabEvent": gitlabEvent,
	}), nil
}
