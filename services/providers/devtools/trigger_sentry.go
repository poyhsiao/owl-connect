package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

var (
	sentrySignaturePattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	sentrySourceEvents     = []string{"issue.alert"}
)

type sentryApplicationSource struct{}

func newSentryApplicationSource() *sentryApplicationSource { return &sentryApplicationSource{} }

func (s *sentryApplicationSource) Kind() string          { return "sentry" }
func (s *sentryApplicationSource) Provider() string      { return "sentry" }
func (s *sentryApplicationSource) MaximumBodyBytes() int { return 64 * 1024 }
func (s *sentryApplicationSource) Managed() bool         { return false }

func (s *sentryApplicationSource) Initialize(input map[string]any, accountID string) (contract.TriggerSourceConfiguration, error) {
	if kind, ok := input["kind"].(string); ok && kind != "" && kind != "sentry" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Sentry organization identity.")
	}
	if accountID == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Connector must provide the verified Sentry organization identity.")
	}
	eventTypes, err := sentryEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	appID, _ := input["appId"].(string)
	installationID, _ := input["installationId"].(string)
	organizationID, _ := input["organizationId"].(string)
	signingSecret, _ := input["signingSecret"].(string)
	if appID == "" || installationID == "" || organizationID == "" || signingSecret == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid Sentry event source configuration.")
	}
	identity, _ := json.Marshal([]any{input["teamId"], input["connectionId"], appID, installationID, accountID})
	return contract.TriggerSourceConfiguration{
		Identity:   string(identity),
		EventTypes: eventTypes,
		Config: map[string]any{
			"appId":          appID,
			"installationId": installationID,
			"organizationId": organizationID,
			"accountId":      accountID,
		},
		Secrets: map[string]any{"signingSecret": signingSecret},
		State:   map[string]any{},
	}, nil
}

func (s *sentryApplicationSource) VerifyIdentity(ctx context.Context, source contract.TriggerSourceConfiguration, read contract.TriggerSourceIdentityFunc) (contract.TriggerSourceConfiguration, error) {
	if read == nil {
		return source, nil
	}
	identity, err := read(ctx, source.Config)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	if identity == nil || identity["accountId"] != source.Config["accountId"] ||
		identity["appId"] != source.Config["appId"] || identity["installationId"] != source.Config["installationId"] {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "The Sentry installation does not belong to the connected organization and application.")
	}
	organizationSlug, slugOK := identity["organizationSlug"].(string)
	organizationID, idOK := identity["organizationId"].(string)
	if !slugOK || !idOK || organizationSlug == "" || organizationID == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "The Sentry installation does not belong to the connected organization and application.")
	}
	config := providers.TriggerCloneMap(source.Config)
	config["organizationSlug"] = organizationSlug
	config["organizationId"] = organizationID
	source.Config = config
	return source, nil
}

func (s *sentryApplicationSource) Update(source contract.TriggerSourceConfiguration, input map[string]any) (contract.TriggerSourceConfiguration, error) {
	if value, ok := input["verificationToken"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Sentry uses the integration Client Secret.")
	}
	if value, ok := input["encryptKey"]; ok && value != nil {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Sentry uses the integration Client Secret.")
	}
	eventTypes, err := sentryEventTypes(input)
	if err != nil {
		return contract.TriggerSourceConfiguration{}, err
	}
	signingSecret, _ := source.Secrets["signingSecret"].(string)
	if value, ok := input["signingSecret"].(string); ok && value != "" {
		signingSecret = value
	}
	state := source.State
	if signingSecret != sourceSecret(source, "signingSecret") {
		state = map[string]any{}
	}
	return contract.TriggerSourceConfiguration{
		Identity:   source.Identity,
		EventTypes: eventTypes,
		Config:     source.Config,
		Secrets:    map[string]any{"signingSecret": signingSecret},
		State:      state,
	}, nil
}

func (s *sentryApplicationSource) View(source contract.TriggerSourceConfiguration, _ time.Time) map[string]any {
	view := map[string]any{
		"appId":                       configString(source.Config, "appId"),
		"installationId":              configString(source.Config, "installationId"),
		"organizationId":              configString(source.Config, "organizationId"),
		"manageSubscriptions":         false,
		"verificationTokenConfigured": false,
		"encryptKeyConfigured":        false,
		"signingSecretConfigured":     true,
		"verifiedAt":                  sourceVerifiedAt(source.State),
	}
	return view
}

func (s *sentryApplicationSource) Ready(source contract.TriggerSourceConfiguration, _ time.Time) bool {
	_, ok := source.State["verifiedAt"]
	return ok && sourceNumber(source.State["verifiedAt"])
}

func (s *sentryApplicationSource) Receive(_ context.Context, source contract.TriggerSourceConfiguration, body []byte, headers map[string]string, now time.Time, _ contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	signature := headers["sentry-hook-signature"]
	if !sentrySignaturePattern.MatchString(signature) ||
		!providers.TriggerVerifyHMAC(body, signature, sourceSecret(source, "signingSecret"), false) {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Sentry signature.")
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Sentry envelope.")
	}
	installation, ok := payload["installation"].(map[string]any)
	if !ok || installation == nil {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Sentry envelope.")
	}
	empty := func() (contract.TriggerSourceReceiveResult, error) {
		return contract.TriggerSourceReceiveResult{
			Response: &contract.TriggerSourceResponse{Status: 200, Body: "{}", Headers: map[string]string{"content-type": "application/json"}},
			State:    source.State,
		}, nil
	}
	if installation["uuid"] != source.Config["installationId"] || headers["sentry-hook-resource"] != "event_alert" || payload["action"] != "triggered" {
		return empty()
	}
	data, dataOK := payload["data"].(map[string]any)
	event, eventOK := data["event"].(map[string]any)
	if !dataOK || !eventOK {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Invalid Sentry issue alert.")
	}
	eventID, _ := event["event_id"].(string)
	issueID, _ := event["issue_id"].(string)
	ruleName, _ := data["triggered_rule"].(string)
	if eventID == "" || issueID == "" || ruleName == "" {
		return contract.TriggerSourceReceiveResult{}, contract.TriggerSourceReject("Incomplete Sentry issue alert.")
	}
	deliveryID, _ := json.Marshal([]any{source.Config["installationId"], eventID, ruleName})
	state := providers.TriggerCloneMap(source.State)
	state["verifiedAt"] = now.UnixMilli()
	return contract.TriggerSourceReceiveResult{
		State: state,
		Event: &contract.TriggerSourceEvent{
			ID:   string(deliveryID),
			Type: "issue.alert",
			Payload: map[string]any{
				"event":          "issue.alert",
				"deliveryId":     string(deliveryID),
				"organizationId": source.Config["organizationId"],
				"issueId":        issueID,
				"body":           data,
			},
		},
	}, nil
}

func (s *sentryApplicationSource) Matches(config map[string]any, event contract.TriggerSourceEvent) bool {
	if !containsStringValue(config["eventTypes"], event.Type) {
		return false
	}
	body, _ := event.Payload["body"].(map[string]any)
	eventBody, _ := body["event"].(map[string]any)
	if eventBody == nil {
		return false
	}
	if projectIDs := stringListValue(config["projectIds"]); len(projectIDs) > 0 {
		project := ""
		if value, ok := eventBody["project"].(float64); ok {
			project = formatNumber(value)
		} else if value, ok := eventBody["project"].(string); ok {
			project = value
		}
		if !containsString(projectIDs, project) {
			return false
		}
	}
	ruleNames := stringListValue(config["ruleNames"])
	if len(ruleNames) > 0 {
		ruleName, _ := body["triggered_rule"].(string)
		if !containsString(ruleNames, ruleName) {
			return false
		}
	}
	return true
}

func (s *sentryApplicationSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return []contract.TriggerResourceSubscription{}, nil
}

func sentryEventTypes(input map[string]any) ([]string, error) {
	values, ok := providers.TriggerStringList(input["eventTypes"])
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	if len(values) != 1 || values[0] != "issue.alert" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Only Sentry Issue Alert Rule notifications are supported.")
	}
	return values, nil
}

// SentryTriggerExecutor handles sentry.on_issue_alert operations.
type SentryTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewSentryTriggerExecutor() *SentryTriggerExecutor {
	source := newSentryApplicationSource()
	executor := &SentryTriggerExecutor{client: http.DefaultClient, baseURL: sentryAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "sentry",
		TriggerID: "sentry.on_issue_alert",
		Source:    source,
		HooksFor: func(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceHooks {
			return contract.TriggerSourceHooks{Identity: executor.verifyIdentity(ctx, req)}
		},
	}
	return executor
}

func (e *SentryTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *SentryTriggerExecutor) verifyIdentity(ctx context.Context, req contract.TriggerExecuteRequest) contract.TriggerSourceIdentityFunc {
	return func(_ context.Context, config map[string]any) (map[string]any, error) {
		token, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Sentry")
		if err != nil {
			return nil, err
		}
		appID, _ := config["appId"].(string)
		installationID, _ := config["installationId"].(string)
		organizationID, _ := config["organizationId"].(string)
		accountID, _ := config["accountId"].(string)
		if organizationID == "" || appID == "" || installationID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Sentry requires a verified organization, application UUID and installation UUID.")
		}
		headers := map[string]string{"authorization": tokenType + " " + token, "accept": "application/json"}
		organizationURL := e.baseURL + "/organizations/" + url.PathEscape(organizationID) + "/"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: organizationURL, Headers: headers})
		if err != nil {
			return nil, providers.ProviderRedactError(err, token)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderError("Sentry", token, status, raw)
		}
		var organization map[string]any
		if err := json.Unmarshal(raw, &organization); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Sentry organization response.")
		}
		orgID, _ := organization["id"].(string)
		orgSlug, _ := organization["slug"].(string)
		if orgID == "" || orgSlug == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Sentry organization response.")
		}
		cursor := ""
		seen := map[string]bool{}
		for {
			target := e.baseURL + "/organizations/" + url.PathEscape(organizationID) + "/sentry-app-installations/"
			if cursor != "" {
				target += "?cursor=" + url.QueryEscape(cursor)
			}
			var responseHeaders http.Header
			raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
				Method: http.MethodGet, URL: target, Headers: headers, ResponseHeader: &responseHeaders,
			})
			if err != nil {
				return nil, providers.ProviderRedactError(err, token)
			}
			if status < 200 || status >= 300 {
				return nil, providers.ProviderError("Sentry", token, status, raw)
			}
			var installations []map[string]any
			if err := json.Unmarshal(raw, &installations); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Sentry installations response.")
			}
			for _, item := range installations {
				app, _ := item["app"].(map[string]any)
				organization, _ := item["organization"].(map[string]any)
				if app == nil || organization == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Sentry installation.")
				}
				if item["uuid"] != installationID {
					continue
				}
				if app["uuid"] != appID || item["status"] != "installed" || organization["slug"] != orgSlug {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Sentry integration is not installed in the connected organization.")
				}
				return map[string]any{
					"accountId":        accountID,
					"organizationId":   orgID,
					"organizationSlug": orgSlug,
					"appId":            appID,
					"installationId":   installationID,
				}, nil
			}
			next := nextSentryCursor(responseHeaders.Get("link"))
			if next == "" {
				break
			}
			if seen[next] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Sentry installation pagination.")
			}
			seen[next] = true
			cursor = next
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "Install the selected Sentry integration in the connected organization first.")
	}
}

func nextSentryCursor(link string) string {
	for _, part := range strings.Split(link, ",") {
		if !strings.Contains(part, `rel="next"`) || !strings.Contains(part, `results="true"`) {
			continue
		}
		start := strings.Index(part, `cursor="`)
		if start < 0 {
			return ""
		}
		rest := part[start+len(`cursor="`):]
		end := strings.Index(rest, `"`)
		if end < 0 {
			return ""
		}
		return rest[:end]
	}
	return ""
}

func sourceSecret(source contract.TriggerSourceConfiguration, key string) string {
	value, _ := source.Secrets[key].(string)
	return value
}

func configString(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return value
}

func sourceVerifiedAt(state map[string]any) any {
	value, ok := state["verifiedAt"]
	if !ok || !sourceNumber(value) {
		return nil
	}
	millis, _ := providers.TriggerInt64(value)
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

func sourceNumber(value any) bool {
	_, ok := providers.TriggerInt64(value)
	return ok
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsStringValue(value any, target string) bool {
	list, ok := providers.TriggerStringList(value)
	return ok && containsString(list, target)
}

func stringListValue(value any) []string {
	list, ok := providers.TriggerStringList(value)
	if !ok {
		return nil
	}
	return list
}

func formatNumber(value float64) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
