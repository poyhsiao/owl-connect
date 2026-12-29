package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var jiraTriggerEvents = []string{"jira:issue_created", "jira:issue_updated", "comment_created"}

const jiraDay = 24 * time.Hour

type jiraProjectSource struct{}

func newJiraProjectSource() *jiraProjectSource { return &jiraProjectSource{} }

func (s *jiraProjectSource) Kind() string          { return "jira" }
func (s *jiraProjectSource) Provider() string      { return "jira" }
func (s *jiraProjectSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *jiraProjectSource) Managed() bool         { return true }

func (s *jiraProjectSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "jira" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Choose a verified Jira Cloud OAuth connection.")
	}
	if !strings.HasPrefix(accountID, "jira:") {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Choose a verified Jira Cloud OAuth connection.")
	}
	eventTypes, err := jiraTriggerEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config:     map[string]any{"accountId": accountID, "project": input["project"]},
		Secrets:    map[string]any{},
		State:      map[string]any{},
	}, nil
}

func (s *jiraProjectSource) VerifyIdentity(ctx context.Context, source contract.TriggerSourceConfiguration, read contract.TriggerSourceIdentityFunc) (contract.TriggerSourceConfiguration, error) {
	if read == nil {
		return source, nil
	}
	identity, err := read(ctx, source.Config)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	if identity == nil || identity["accountId"] != source.Config["accountId"] {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Jira did not return the selected project and site identity.")
	}
	cloudID, cloudOK := identity["cloudId"].(string)
	userID, userOK := identity["userId"].(string)
	projectID, projectOK := identity["projectId"].(string)
	projectKey, keyOK := identity["projectKey"].(string)
	siteURL, siteOK := identity["siteUrl"].(string)
	if !cloudOK || !userOK || !projectOK || !keyOK || !siteOK || cloudID == "" || userID == "" || projectID == "" || projectKey == "" || siteURL == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Jira did not return the selected project and site identity.")
	}
	if existing, ok := source.Config["projectId"].(string); ok && existing != "" {
		if source.Config["cloudId"] != cloudID || existing != projectID || source.Config["userId"] != userID {
			return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "The Jira project, site or user changed. Recreate the event source.")
		}
	} else {
		var parts []any
		if json.Unmarshal([]byte(source.Identity), &parts) == nil {
			parts = append(parts, cloudID, projectID, userID)
			encoded, _ := json.Marshal(parts)
			source.Identity = string(encoded)
		}
	}
	config := providers.TriggerCloneMap(source.Config)
	for key, value := range identity {
		config[key] = value
	}
	source.Config = config
	return source, nil
}

func (s *jiraProjectSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	for _, key := range []string{"verificationToken", "encryptKey", "signingSecret"} {
		if value, ok := input[key]; ok && value != nil {
			return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Jira OAuth callback verification is owned by Connector.")
		}
	}
	eventTypes, err := jiraTriggerEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	return contract.TriggerSourceConfiguration{
		Identity:   source.Identity,
		EventTypes: eventTypes,
		Config:     source.Config,
		Secrets:    source.Secrets,
		State:      source.State,
	}, nil
}

func (s *jiraProjectSource) View(source contract.TriggerSourceConfiguration, now time.Time) map[string]any {
	resource, _ := source.State["resource"].(map[string]any)
	expiresAt, hasExpires := providers.TriggerInt64(resource["expiresAt"])
	expired := resource != nil && hasExpires && expiresAt <= now.UnixMilli()
	status := ""
	if expired {
		status = "error"
	} else {
		status, _ = source.State["resourceStatus"].(string)
	}
	if status != "pending" && status != "ready" && status != "error" {
		status = "idle"
	}
	var lastError any
	if expired {
		lastError = "The Jira webhook expired. Restore Connector access and retry publication."
	} else if value, ok := source.State["lastError"].(string); ok {
		lastError = value
	}
	return map[string]any{
		"appId":                       stringConfig(source.Config, "cloudId"),
		"projectId":                   stringConfig(source.Config, "projectId"),
		"projectKey":                  stringConfig(source.Config, "projectKey"),
		"subscriptionStatus":          status,
		"lastError":                   lastError,
		"manageSubscriptions":         true,
		"verificationTokenConfigured": false,
		"encryptKeyConfigured":        false,
		"verifiedAt":                  jiraVerifiedAt(source.State),
	}
}

func (s *jiraProjectSource) Ready(source contract.TriggerSourceConfiguration, now time.Time) bool {
	if source.State["resourceStatus"] != "ready" {
		return false
	}
	resource, ok := source.State["resource"].(map[string]any)
	if !ok || resource == nil {
		return false
	}
	expiresAt, ok := providers.TriggerInt64(resource["expiresAt"])
	return ok && expiresAt > now.UnixMilli()
}

func (s *jiraProjectSource) Receive(ctx context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, _ time.Time, hooks contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	resource, ok := source.State["resource"].(map[string]any)
	webhookID, hasWebhook := providers.TriggerInt64(resource["webhookId"])
	if !ok || !hasWebhook || source.State["resourceStatus"] != "ready" {
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 503, Body: ""},
			State:    source.State,
		}, nil
	}
	if hooks.Receive == nil {
		return contract.TriggerSourceReceiveResult{}, contract.Errorf(contract.ErrInvalidInput, "Jira callback verification is unavailable.")
	}
	config := providers.TriggerCloneMap(source.Config)
	config["webhookId"] = webhookID
	result, err := hooks.Receive(ctx, config, map[string]string{
		"authorization":                  headers["authorization"],
		"x-atlassian-webhook-identifier": headers["x-atlassian-webhook-identifier"],
	}, string(body))
	if err != nil {
		return contract.TriggerSourceReceiveResult{}, err
	}
	switch result["outcome"] {
	case "unauthorized":
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 401, Body: ""},
			State:    source.State,
		}, nil
	case "ignored":
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: "{}", Headers: map[string]string{"content-type": "application/json"}},
			State:    source.State,
		}, nil
	case "event":
		id, _ := result["id"].(string)
		eventType, _ := result["type"].(string)
		payload, payloadOK := result["payload"].(map[string]any)
		if id == "" || eventType == "" || !jiraTriggerEventType(eventType) || !payloadOK {
			return contract.TriggerSourceReceiveResult{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Jira verified event.")
		}
		return contract.TriggerSourceReceiveResult{
			Event: &contract.TriggerSourceEvent{ID: id, Type: eventType, Payload: payload},
		}, nil
	default:
		return contract.TriggerSourceReceiveResult{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Jira verification response.")
	}
}

func (s *jiraProjectSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	return jiraEventListContains(config["eventTypes"], event.Type)
}

func (s *jiraProjectSource) Resources(source contract.TriggerSourceConfiguration, _ map[string]any, endpointURL string) ([]contract.TriggerResourceSubscription, error) {
	if endpointURL == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Jira requires a public callback URL.")
	}
	return []contract.TriggerResourceSubscription{{
		Key:    "project",
		Config: map[string]any{"projectId": source.Config["projectId"], "endpointUrl": endpointURL},
	}}, nil
}

func jiraTriggerEventTypes(input map[string]any) ([]string, error) {
	values, ok := providers.TriggerStringList(input["eventTypes"])
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	for _, value := range values {
		if !jiraTriggerEventType(value) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported Jira event.")
		}
	}
	return values, nil
}

func jiraTriggerEventType(value string) bool {
	for _, candidate := range jiraTriggerEvents {
		if candidate == value {
			return true
		}
	}
	return false
}

func jiraEventListContains(value any, target string) bool {
	list, ok := providers.TriggerStringList(value)
	if !ok {
		return false
	}
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func stringConfig(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return value
}

func jiraVerifiedAt(state map[string]any) any {
	value, ok := state["verifiedAt"]
	if !ok {
		return nil
	}
	millis, ok := providers.TriggerInt64(value)
	if !ok {
		return nil
	}
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

// JiraTriggerExecutor handles jira.on_issue_event operations.
type JiraTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewJiraTriggerExecutor() *JiraTriggerExecutor {
	source := newJiraProjectSource()
	executor := &JiraTriggerExecutor{client: http.DefaultClient, baseURL: jiraAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "jira",
		TriggerID: "jira.on_issue_event",
		Source:    source,
		HooksFor: func(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceHooks {
			return contract.TriggerSourceHooks{
				Identity: executor.sourceIdentity(ctx, req),
				Receive:  executor.sourceReceive(ctx, req),
			}
		},
		Reconcile: executor.reconcile,
		Resource:  executor.reconcile,
	}
	return executor
}

func (e *JiraTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type jiraTriggerConnection struct {
	token        string
	tokenType    string
	clientSecret string
	cloudID      string
	baseURL      string
}

func (e *JiraTriggerExecutor) connection(req contract.TriggerExecuteRequest) (jiraTriggerConnection, error) {
	accountID := providers.TriggerAccountID(req)
	cloudID := ""
	if strings.HasPrefix(accountID, "jira:") {
		cloudID = strings.TrimPrefix(accountID, "jira:")
		if index := strings.Index(cloudID, ":"); index >= 0 {
			cloudID = cloudID[:index]
		}
	}
	if req.AuthType != "" && req.AuthType != "oauth2" {
		return jiraTriggerConnection{}, &contract.RuntimeError{Code: "trigger_connection_error", Status: 409, Message: "Jira Cloud OAuth and the matching application client secret are required. Reconnect with webhook permissions."}
	}
	token, tokenType, values, err := providers.ProviderOAuthCredential(req.Credentials, "Jira")
	if err != nil {
		return jiraTriggerConnection{}, err
	}
	var raw map[string]any
	_ = json.Unmarshal([]byte(req.Credentials), &raw)
	clientSecret, _ := raw["clientSecret"].(string)
	if clientSecret == "" && values["clientSecret"] != "" {
		clientSecret = values["clientSecret"]
	}
	if cloudID == "" || clientSecret == "" {
		return jiraTriggerConnection{}, &contract.RuntimeError{Code: "trigger_connection_error", Status: 409, Message: "Jira Cloud OAuth and the matching application client secret are required. Reconnect with webhook permissions."}
	}
	base := strings.TrimRight(e.baseURL, "/")
	if e.baseURL == jiraAPIBaseURL {
		base = "https://api.atlassian.com/ex/jira/" + url.PathEscape(cloudID) + "/rest/api/3"
	}
	return jiraTriggerConnection{token: token, tokenType: tokenType, clientSecret: clientSecret, cloudID: cloudID, baseURL: base}, nil
}

func (e *JiraTriggerExecutor) sourceIdentity(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceIdentityFunc {
	return func(_ context.Context, config map[string]any) (map[string]any, error) {
		conn, err := e.connection(req)
		if err != nil {
			return nil, err
		}
		projectValue := config["projectId"]
		if projectValue == nil {
			projectValue = config["project"]
		}
		project, _ := projectValue.(string)
		if project == "" || len(project) > 256 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Choose a Jira project.")
		}
		projectData, err := e.getJSON(ctx, conn, "/project/"+url.PathEscape(project))
		if err != nil {
			return nil, err
		}
		userData, err := e.getJSON(ctx, conn, "/myself")
		if err != nil {
			return nil, err
		}
		siteData, err := e.getJSON(ctx, conn, "/serverInfo")
		if err != nil {
			return nil, err
		}
		projectID, _ := projectData["id"].(string)
		projectKey, _ := projectData["key"].(string)
		userID, _ := userData["accountId"].(string)
		siteURL, _ := siteData["baseUrl"].(string)
		if !jiraProjectID(projectID) || projectKey == "" || userID == "" || siteURL == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jira did not return a verified project, user and site.")
		}
		parsed, err := url.Parse(siteURL)
		if err != nil || parsed.Scheme != "https" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Jira Cloud site URL.")
		}
		return map[string]any{
			"accountId":  providers.TriggerAccountID(req),
			"cloudId":    conn.cloudID,
			"userId":     userID,
			"projectId":  projectID,
			"projectKey": projectKey,
			"siteUrl":    parsed.Scheme + "://" + parsed.Host,
		}, nil
	}
}

func (e *JiraTriggerExecutor) sourceReceive(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceReceiveFunc {
	return func(_ context.Context, config map[string]any, headers map[string]string, rawBody string) (map[string]any, error) {
		conn, err := e.connection(req)
		if err != nil {
			return nil, err
		}
		if cloudID, _ := config["cloudId"].(string); cloudID != "" && cloudID != conn.cloudID {
			return nil, &contract.RuntimeError{Code: "trigger_connection_error", Status: 409, Message: "The Jira connection belongs to another site."}
		}
		authorization := headers["authorization"]
		if !strings.HasPrefix(authorization, "Bearer ") {
			return map[string]any{"outcome": "unauthorized"}, nil
		}
		if !providers.TriggerVerifyJWT(strings.TrimPrefix(authorization, "Bearer "), conn.clientSecret, providers.TriggerNow(req)) {
			return map[string]any{"outcome": "unauthorized"}, nil
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(rawBody), &payload); err != nil || payload == nil {
			return map[string]any{"outcome": "unauthorized"}, nil
		}
		eventType, _ := payload["webhookEvent"].(string)
		if !jiraTriggerEventType(eventType) {
			return map[string]any{"outcome": "ignored"}, nil
		}
		matchedIDs, _ := payload["matchedWebhookIds"].([]any)
		webhookID, hasWebhook := providers.TriggerInt64(config["webhookId"])
		matched := false
		for _, item := range matchedIDs {
			if id, ok := providers.TriggerInt64(item); ok && hasWebhook && id == webhookID {
				matched = true
			}
		}
		if !matched {
			return map[string]any{"outcome": "ignored"}, nil
		}
		issue, _ := payload["issue"].(map[string]any)
		if issue == nil {
			return map[string]any{"outcome": "ignored"}, nil
		}
		issueID, _ := issue["id"].(string)
		issueSelf, _ := issue["self"].(string)
		fields, _ := issue["fields"].(map[string]any)
		project, _ := fields["project"].(map[string]any)
		if issueID == "" || issueSelf == "" || project == nil || project["id"] != config["projectId"] {
			return map[string]any{"outcome": "ignored"}, nil
		}
		parsed, err := url.Parse(issueSelf)
		if err != nil || parsed.Scheme+"://"+parsed.Host != config["siteUrl"] {
			return map[string]any{"outcome": "ignored"}, nil
		}
		deliveryID := headers["x-atlassian-webhook-identifier"]
		if deliveryID == "" || len(deliveryID) > 256 {
			return map[string]any{"outcome": "unauthorized"}, nil
		}
		if eventType == "comment_created" {
			comment, _ := payload["comment"].(map[string]any)
			if _, ok := comment["id"].(string); !ok {
				return map[string]any{"outcome": "unauthorized"}, nil
			}
		}
		return map[string]any{
			"outcome": "event",
			"id":      deliveryID,
			"type":    eventType,
			"payload": map[string]any{
				"event":      eventType,
				"deliveryId": deliveryID,
				"cloudId":    conn.cloudID,
				"issueId":    issueID,
				"body":       payload,
			},
		}, nil
	}
}

func (e *JiraTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	conn, err := e.connection(req)
	if err != nil {
		return nil, err
	}
	config, _ := providers.TriggerMap(req.Input["config"])
	projectID, _ := config["projectId"].(string)
	if !jiraProjectID(projectID) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "A verified Jira project ID is required.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	endpoint, err := url.Parse(endpointURL)
	if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Fragment != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Jira requires a public HTTPS callback without credentials or a fragment.")
	}
	active := true
	if value, ok := req.Input["active"].(bool); ok {
		active = value
	}
	now := providers.TriggerNow(req)
	nowMillis := now.UnixMilli()
	saved := map[string]any{}
	if state != nil && state.Subscription != nil {
		saved = providers.TriggerCloneMap(state.Subscription)
	}
	save := func(value map[string]any) error {
		if state != nil && state.SaveSubscription != nil {
			return state.SaveSubscription(value, now.Add(jiraDay))
		}
		return nil
	}
	if active {
		checkedAt, checkedOK := providers.TriggerInt64(saved["checkedAt"])
		expiresAt, expiresOK := providers.TriggerInt64(saved["expiresAt"])
		if checkedOK && expiresOK && checkedAt+jiraDay.Milliseconds() > nowMillis && expiresAt-7*jiraDay.Milliseconds() > nowMillis {
			return map[string]any{"outcome": "ready"}, nil
		}
	}
	all, err := e.listWebhooks(ctx, conn)
	if err != nil {
		return nil, err
	}
	own := func() (jiraWebhook, error) {
		var matches []jiraWebhook
		for _, item := range all {
			if item.url == endpoint.String() {
				matches = append(matches, item)
			}
		}
		if len(matches) > 1 {
			return jiraWebhook{}, contract.Errorf(contract.ErrInvalidInput, "Multiple Jira webhooks use this source callback. Resolve the duplicate subscriptions before retrying.")
		}
		if len(matches) == 0 {
			return jiraWebhook{}, nil
		}
		return matches[0], nil
	}
	hook, err := own()
	if err != nil {
		return nil, err
	}
	if !active {
		if hook.id != 0 {
			if err := e.deleteWebhook(ctx, conn, hook.id); err != nil {
				return nil, err
			}
		} else if saved["creating"] == true {
			return nil, &contract.RuntimeError{Code: "trigger_subscription_uncertain", Status: 409, Message: "Jira registration is still uncertain. Confirm the remote webhook before cleanup."}
		}
		if err := save(map[string]any{}); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	if hook.id == 0 {
		if saved["creating"] == true {
			return nil, &contract.RuntimeError{Code: "trigger_subscription_uncertain", Status: 409, Message: "Jira registration is uncertain and no matching webhook is visible. Retry after checking Jira; do not create another source."}
		}
		if len(all) >= 5 {
			return nil, &contract.RuntimeError{Code: "trigger_quota_exceeded", Status: 409, Message: "Jira OAuth webhook quota reached: five subscriptions per application, user and site. Remove an unused subscription, then retry."}
		}
		if err := save(map[string]any{"creating": true}); err != nil {
			return nil, err
		}
		raw, status, err := e.jiraCallRaw(ctx, conn, http.MethodPost, "/webhook", nil, map[string]any{
			"url": endpoint.String(),
			"webhooks": []any{map[string]any{
				"jqlFilter": "project = " + projectID,
				"events":    jiraTriggerEvents,
			}},
		})
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			if status >= 400 && status < 500 {
				_ = save(map[string]any{})
			}
			message := "Jira webhook registration failed. Check OAuth scopes, callback domain and webhook quota."
			if status == 429 || status >= 500 {
				return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira registration returned no confirmed webhook ID."}
		}
		results, ok := body["webhookRegistrationResult"].([]any)
		if !ok || len(results) != 1 {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira registration returned no confirmed webhook ID."}
		}
		created, _ := results[0].(map[string]any)
		if errors, ok := created["errors"].([]any); ok && len(errors) > 0 {
			_ = save(map[string]any{})
			parts := make([]string, 0, len(errors))
			for _, item := range errors {
				if text, ok := item.(string); ok {
					parts = append(parts, text)
				}
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "Jira rejected the webhook: %s", strings.Join(parts, "; "))
		}
		createdID, ok := providers.TriggerInt64(created["createdWebhookId"])
		if !ok || createdID <= 0 {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira registration returned no confirmed webhook ID."}
		}
		if err := save(map[string]any{"creating": true, "webhookId": createdID}); err != nil {
			return nil, err
		}
		all, err = e.listWebhooks(ctx, conn)
		if err != nil {
			return nil, err
		}
		hook, err = own()
		if err != nil {
			return nil, err
		}
		if hook.id != createdID {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "The newly registered Jira webhook is not yet visible."}
		}
	}
	if hook.jqlFilter != "project = "+projectID || !sameStrings(hook.events, jiraTriggerEvents) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Jira webhook no longer matches this source's project and events. Remove the source subscription before recreating it.")
	}
	if hook.expiresAt-7*jiraDay.Milliseconds() <= nowMillis {
		if _, _, err := e.jiraCall(ctx, conn, http.MethodPut, "/webhook/refresh", nil, map[string]any{"webhookIds": []any{hook.id}}); err != nil {
			return nil, err
		}
		all, err = e.listWebhooks(ctx, conn)
		if err != nil {
			return nil, err
		}
		previous := hook.id
		hook, err = own()
		if err != nil {
			return nil, err
		}
		if hook.id != previous || hook.expiresAt-7*jiraDay.Milliseconds() <= nowMillis {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira did not confirm the renewed webhook expiration."}
		}
	}
	if err := save(map[string]any{"webhookId": hook.id, "expiresAt": hook.expiresAt, "checkedAt": nowMillis}); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

type jiraWebhook struct {
	id        int64
	url       string
	jqlFilter string
	events    []string
	expiresAt int64
}

func (e *JiraTriggerExecutor) listWebhooks(ctx context.Context, conn jiraTriggerConnection) ([]jiraWebhook, error) {
	var items []jiraWebhook
	startAt := 0
	for {
		query := url.Values{}
		query.Set("startAt", formatInt(startAt))
		query.Set("maxResults", "100")
		raw, status, err := e.jiraCall(ctx, conn, http.MethodGet, "/webhook", query, nil)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira webhook list failed."}
		}
		var page map[string]any
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Invalid Jira webhook page."}
		}
		values, valuesOK := page["values"].([]any)
		isLast, lastOK := page["isLast"].(bool)
		if !valuesOK || !lastOK {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Invalid Jira webhook page."}
		}
		for _, item := range values {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Invalid Jira webhook record."}
			}
			id, idOK := providers.TriggerInt64(record["id"])
			itemURL, _ := record["url"].(string)
			jql, _ := record["jqlFilter"].(string)
			events, eventsOK := providers.TriggerStringList(record["events"])
			expiration, _ := record["expirationDate"].(string)
			expiresAt, parseErr := time.Parse(time.RFC3339Nano, expiration)
			if !idOK || id <= 0 || itemURL == "" || jql == "" || !eventsOK || parseErr != nil {
				return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Invalid Jira webhook record."}
			}
			items = append(items, jiraWebhook{id: id, url: itemURL, jqlFilter: jql, events: events, expiresAt: expiresAt.UnixMilli()})
		}
		if isLast {
			return items, nil
		}
		if len(values) == 0 {
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Invalid Jira webhook pagination."}
		}
		startAt += len(values)
	}
}

func (e *JiraTriggerExecutor) deleteWebhook(ctx context.Context, conn jiraTriggerConnection, id int64) error {
	_, status, err := e.jiraCall(ctx, conn, http.MethodDelete, "/webhook", nil, map[string]any{"webhookIds": []any{id}})
	if err != nil {
		return err
	}
	if status == 404 || (status >= 200 && status < 300) {
		return nil
	}
	if status >= 400 && status < 500 && status != 429 {
		return contract.Errorf(contract.ErrInvalidInput, "Webhook DELETE request failed (HTTP %d). Check resource access and webhook permissions.", status)
	}
	return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Webhook DELETE request failed."}
}

func (e *JiraTriggerExecutor) getJSON(ctx context.Context, conn jiraTriggerConnection, path string) (map[string]any, error) {
	raw, status, err := e.jiraCall(ctx, conn, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Jira request failed (HTTP %d). Check OAuth scopes and project access.", status)
	}
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jira returned invalid JSON.")
	}
	return object, nil
}

func (e *JiraTriggerExecutor) jiraCall(ctx context.Context, conn jiraTriggerConnection, method, path string, query url.Values, body any) ([]byte, int, error) {
	raw, status, err := e.jiraCallRaw(ctx, conn, method, path, query, body)
	if err != nil {
		return raw, status, err
	}
	if status >= 200 && status < 300 {
		return raw, status, nil
	}
	if method == http.MethodDelete && status == 404 {
		return raw, status, nil
	}
	if status >= 400 && status < 500 && status != 429 {
		return raw, status, contract.Errorf(contract.ErrInvalidInput, "Jira webhook request failed (HTTP %d). Check OAuth scopes, callback domain and webhook quota.", status)
	}
	return raw, status, &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: "Jira webhook request failed."}
}

func (e *JiraTriggerExecutor) jiraCallRaw(ctx context.Context, conn jiraTriggerConnection, method, path string, query url.Values, body any) ([]byte, int, error) {
	target := conn.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": conn.tokenType + " " + conn.token,
		"user-agent":    providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: target, Headers: headers, Body: body})
	if err != nil {
		return nil, 0, providers.ProviderRedactAll(err, conn.token, conn.clientSecret)
	}
	return raw, status, nil
}

func jiraProjectID(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for _, value := range right {
		found := false
		for _, candidate := range left {
			if candidate == value {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func formatInt(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
