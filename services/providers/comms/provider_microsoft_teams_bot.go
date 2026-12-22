package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	teamsBotDefaultTextFormat = "markdown"
	teamsBotTokenRefreshSkew  = time.Minute
)

// teamsBotAllowedServiceHostSuffixes are the Bot Connector hosts Microsoft
// documents for Teams: the public service, GCC, and GCC High / DoD. A token is
// never sent to any other host, even one supplied as input.
var teamsBotAllowedServiceHostSuffixes = []string{
	"smba.trafficmanager.net",
	"teams.microsoft.com",
	"teams.microsoft.us",
}

var teamsBotThreadID = regexp.MustCompile(`^[1-9][0-9]*$`)

type teamsBotCloud struct {
	loginEndpoint string
	scope         string
}

var (
	teamsBotPublicCloud = teamsBotCloud{
		loginEndpoint: "https://login.microsoftonline.com",
		scope:         "https://api.botframework.com/.default",
	}
	// GCC High and DoD share the sovereign login endpoint and Bot Framework scope.
	teamsBotGovernmentCloud = teamsBotCloud{
		loginEndpoint: "https://login.microsoftonline.us",
		scope:         "https://api.botframework.us/.default",
	}
)

const teamsBotGovernmentHostSuffix = "teams.microsoft.us"

type teamsBotCredential struct {
	AppID        string `json:"appId"`
	ClientSecret string `json:"clientSecret"`
	TenantID     string `json:"tenantId"`
	ServiceURL   string `json:"serviceUrl"`
}

type teamsBotToken struct {
	token     string
	expiresAt time.Time
}

// teamsBotExecutor implements the Microsoft Teams Bot Connector actions and
// the app-registration credential identity query.
type teamsBotExecutor struct {
	client *http.Client
	now    func() time.Time
	mu     sync.Mutex
	tokens map[string]teamsBotToken
	// loginEndpoint and serviceHosts override the Microsoft defaults in tests.
	loginEndpoint string
	serviceHosts  []string
}

func NewTeamsBotExecutor() *teamsBotExecutor {
	return &teamsBotExecutor{
		client: http.DefaultClient,
		now:    time.Now,
		tokens: make(map[string]teamsBotToken),
	}
}

func (e *teamsBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	serviceURL, err := e.resolveServiceURL(req.Input, credential)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "microsoft_teams_bot.send_message":
		path, err := teamsBotConversationPath(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := teamsBotMessageActivity(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.connector(ctx, credential, serviceURL, http.MethodPost, path+"/activities", nil, body)
		if err != nil {
			return nil, err
		}
		return teamsBotResourceResponse(payload), nil
	case "microsoft_teams_bot.reply_to_message":
		path, err := teamsBotActivityPath(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := teamsBotMessageActivity(req.Input)
		if err != nil {
			return nil, err
		}
		activityID, _ := providers.ProviderInputString(req.Input, "activityId")
		body["replyToId"] = activityID
		payload, err := e.connector(ctx, credential, serviceURL, http.MethodPost, path, nil, body)
		if err != nil {
			return nil, err
		}
		return teamsBotResourceResponse(payload), nil
	case "microsoft_teams_bot.update_message":
		path, err := teamsBotActivityPath(req.Input)
		if err != nil {
			return nil, err
		}
		body, err := teamsBotMessageActivity(req.Input)
		if err != nil {
			return nil, err
		}
		activityID, _ := providers.ProviderInputString(req.Input, "activityId")
		body["id"] = activityID
		payload, err := e.connector(ctx, credential, serviceURL, http.MethodPut, path, nil, body)
		if err != nil {
			return nil, err
		}
		return teamsBotResourceResponse(payload), nil
	case "microsoft_teams_bot.delete_message":
		path, err := teamsBotActivityPath(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := e.connector(ctx, credential, serviceURL, http.MethodDelete, path, nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil
	case "microsoft_teams_bot.create_conversation":
		body, err := teamsBotCreateConversationBody(req.Input, credential)
		if err != nil {
			return nil, err
		}
		payload, err := e.connector(ctx, credential, serviceURL, http.MethodPost, "/v3/conversations", nil, body)
		if err != nil {
			return nil, err
		}
		return teamsBotCreatedConversation(payload)
	case "microsoft_teams_bot.list_conversation_members":
		path, err := teamsBotConversationPath(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if pageSize, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(pageSize))
		}
		if token := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "continuationToken")); token != "" {
			query.Set("continuationToken", token)
		}
		payload, err := e.connector(ctx, credential, serviceURL, http.MethodGet, path+"/pagedMembers", query, nil)
		if err != nil {
			return nil, err
		}
		return teamsBotMembersPage(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity mints one connector token to prove the app registration
// credentials work, and reports the application id as the account identity.
func (e *teamsBotExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.connectorToken(ctx, parsed, parsed.ServiceURL, true); err != nil {
		return "", err
	}
	return parsed.AppID, nil
}

// readTeamsBotCredential decodes the custom credential fields, rejecting a
// default service URL outside the Bot Connector allow-list.
func (e *teamsBotExecutor) readCredential(credentials string) (teamsBotCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return teamsBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Microsoft Teams Bot Connection credential is required.")
	}
	var credential teamsBotCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return teamsBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Microsoft Teams Bot Connection credential must be a JSON object.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	credential.TenantID = strings.TrimSpace(credential.TenantID)
	for _, field := range []struct{ name, value string }{
		{"appId", credential.AppID},
		{"clientSecret", credential.ClientSecret},
		{"tenantId", credential.TenantID},
	} {
		if field.value == "" {
			return teamsBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Microsoft Teams Bot Connection credential needs %s.", field.name)
		}
	}
	if serviceURL := strings.TrimSpace(credential.ServiceURL); serviceURL != "" {
		normalized, err := e.normalizeServiceURL(serviceURL)
		if err != nil {
			return teamsBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Microsoft Teams Bot Connection serviceUrl %s.", err)
		}
		credential.ServiceURL = normalized
	} else {
		credential.ServiceURL = ""
	}

	return credential, nil
}

// normalizeTeamsBotServiceURL validates a Bot Connector URL and returns it
// without query, fragment, or trailing slash.
func (e *teamsBotExecutor) normalizeServiceURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("must be an absolute https URL")
	}
	if parsed.Scheme != "https" {
		return "", fmt.Errorf("must use https")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("must not contain credentials")
	}
	host := strings.ToLower(parsed.Hostname())
	allowed := false
	for _, suffix := range e.allowedServiceHosts() {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("must be a Microsoft Teams Bot Connector host")
	}

	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func (e *teamsBotExecutor) resolveServiceURL(input map[string]any, credential teamsBotCredential) (string, error) {
	if requested := strings.TrimSpace(providers.ProviderOptionalString(input, "serviceUrl")); requested != "" {
		normalized, err := e.normalizeServiceURL(requested)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "serviceUrl %s.", err)
		}
		return normalized, nil
	}
	if credential.ServiceURL == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "serviceUrl is required when the credential has no default service URL.")
	}

	return credential.ServiceURL, nil
}

func (e *teamsBotExecutor) cloudFor(serviceURL string) teamsBotCloud {
	host := ""
	if serviceURL != "" {
		if parsed, err := url.Parse(serviceURL); err == nil {
			host = strings.ToLower(parsed.Hostname())
		}
	}
	cloud := teamsBotPublicCloud
	if host == teamsBotGovernmentHostSuffix || strings.HasSuffix(host, "."+teamsBotGovernmentHostSuffix) {
		cloud = teamsBotGovernmentCloud
	}
	if e.loginEndpoint != "" {
		cloud.loginEndpoint = e.loginEndpoint
	}

	return cloud
}

func (e *teamsBotExecutor) allowedServiceHosts() []string {
	if len(e.serviceHosts) > 0 {
		return e.serviceHosts
	}

	return teamsBotAllowedServiceHostSuffixes
}

func (e *teamsBotExecutor) currentTime() time.Time {
	if e.now == nil {
		return time.Now()
	}

	return e.now()
}

func teamsBotConversationPath(input map[string]any) (string, error) {
	conversationID, err := providers.ProviderInputString(input, "conversationId")
	if err != nil {
		return "", err
	}
	threadID := strings.TrimSpace(providers.ProviderOptionalString(input, "threadId"))
	if threadID == "" {
		return "/v3/conversations/" + url.PathEscape(conversationID), nil
	}
	// Teams routes a channel-thread message by the root message id appended to
	// the conversation id; any existing suffix is replaced.
	if !teamsBotThreadID.MatchString(threadID) {
		return "", contract.Errorf(contract.ErrInvalidInput, "threadId must be the numeric ID of the thread's root message.")
	}
	baseID := strings.SplitN(conversationID, ";", 2)[0]

	return "/v3/conversations/" + url.PathEscape(baseID+";messageid="+threadID), nil
}

func teamsBotActivityPath(input map[string]any) (string, error) {
	conversation, err := teamsBotConversationPath(input)
	if err != nil {
		return "", err
	}
	activityID, err := providers.ProviderInputString(input, "activityId")
	if err != nil {
		return "", err
	}

	return conversation + "/activities/" + url.PathEscape(activityID), nil
}

func teamsBotMessageActivity(input map[string]any) (map[string]any, error) {
	text, err := providers.ProviderInputString(input, "text")
	if err != nil {
		return nil, err
	}
	format := strings.TrimSpace(providers.ProviderOptionalString(input, "textFormat"))
	if format == "" {
		format = teamsBotDefaultTextFormat
	}

	return map[string]any{"type": "message", "text": text, "textFormat": format}, nil
}

func teamsBotCreateConversationBody(input map[string]any, credential teamsBotCredential) (map[string]any, error) {
	memberID := strings.TrimSpace(providers.ProviderOptionalString(input, "memberId"))
	teamID := strings.TrimSpace(providers.ProviderOptionalString(input, "teamId"))
	if (memberID == "") == (teamID == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of memberId or teamId.")
	}
	tenantID := strings.TrimSpace(providers.ProviderOptionalString(input, "tenantId"))
	if tenantID == "" {
		tenantID = credential.TenantID
	}
	bot := map[string]any{"id": "28:" + credential.AppID}
	tenant := map[string]any{"id": tenantID}

	if memberID != "" {
		body := map[string]any{
			"isGroup":     false,
			"bot":         bot,
			"members":     []any{map[string]any{"id": memberID}},
			"tenantId":    tenantID,
			"channelData": map[string]any{"tenant": tenant},
		}
		if strings.TrimSpace(providers.ProviderOptionalString(input, "text")) != "" {
			activity, err := teamsBotMessageActivity(input)
			if err != nil {
				return nil, err
			}
			body["activity"] = activity
		}
		return body, nil
	}

	// A team target is a new thread in the team's general channel and needs its
	// first message.
	activity, err := teamsBotMessageActivity(input)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"isGroup":  true,
		"bot":      bot,
		"tenantId": tenantID,
		"channelData": map[string]any{
			"teamsChannelId": teamID,
			"teamsTeamId":    teamID,
			"channel":        map[string]any{"id": teamID},
			"team":           map[string]any{"id": teamID},
			"tenant":         tenant,
		},
		"activity": activity,
	}, nil
}

func teamsBotResourceResponse(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	out := make(map[string]any, len(record))
	for key, value := range record {
		out[key] = value
	}
	if id, ok := record["id"].(string); ok {
		out["id"] = id
	} else {
		delete(out, "id")
	}

	return out
}

func teamsBotCreatedConversation(payload any) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	out := make(map[string]any, len(record))
	for key, value := range record {
		out[key] = value
	}
	id, ok := record["id"].(string)
	if !ok || strings.TrimSpace(id) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Microsoft Teams Bot response did not include conversation id.")
	}
	out["id"] = id
	for _, field := range []string{"activityId", "serviceUrl"} {
		if value, ok := record[field].(string); ok {
			out[field] = value
		} else {
			delete(out, field)
		}
	}

	return out, nil
}

func teamsBotMembersPage(payload any) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	members, ok := record["members"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Microsoft Teams Bot members response did not include a member list.")
	}
	out := map[string]any{"members": members}
	if token, ok := record["continuationToken"].(string); ok {
		out["continuationToken"] = token
	}

	return out, nil
}

// connector calls the Bot Connector with a bearer token for serviceURL.
func (e *teamsBotExecutor) connector(ctx context.Context, credential teamsBotCredential, serviceURL, method, path string, query url.Values, body map[string]any) (any, error) {
	token, err := e.connectorToken(ctx, credential, serviceURL, false)
	if err != nil {
		return nil, err
	}
	target := serviceURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": "Bearer " + token},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, teamsBotErrorMessage(raw))
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Microsoft Teams Bot response was not JSON.")
	}

	return payload, nil
}

// connectorToken mints (or reuses) a Bot Framework access token. Validation
// never uses the cache so a revoked secret is not accepted from a stale token.
func (e *teamsBotExecutor) connectorToken(ctx context.Context, credential teamsBotCredential, serviceURL string, validate bool) (string, error) {
	cloud := e.cloudFor(serviceURL)
	cacheKey := strings.Join([]string{cloud.loginEndpoint, credential.TenantID, credential.AppID, credential.ClientSecret}, "\x00")
	if !validate {
		e.mu.Lock()
		cached, ok := e.tokens[cacheKey]
		e.mu.Unlock()
		if ok && cached.expiresAt.After(e.currentTime()) {
			return cached.token, nil
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    cloud.loginEndpoint + "/" + url.PathEscape(credential.TenantID) + "/oauth2/v2.0/token",
		Form: url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {credential.AppID},
			"client_secret": {credential.ClientSecret},
			"scope":         {cloud.scope},
		},
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		message := teamsBotErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("Microsoft token request failed with HTTP %d.", status)
		}
		if teamsBotInvalidClient(raw) {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return "", providers.ProviderStatusError(status, message)
	}
	record, err := providers.ProviderJSONObject(raw, "Microsoft Teams Bot token")
	if err != nil {
		return "", err
	}
	token, _ := record["access_token"].(string)
	if strings.TrimSpace(token) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Microsoft Teams Bot token response did not include an access token.")
	}
	if expiresIn, ok := record["expires_in"].(float64); ok && expiresIn > 0 {
		expiresAt := e.currentTime().Add(time.Duration(expiresIn)*time.Second - teamsBotTokenRefreshSkew)
		if expiresAt.Before(e.currentTime()) {
			expiresAt = e.currentTime()
		}
		e.mu.Lock()
		for key, cached := range e.tokens {
			if !cached.expiresAt.After(e.currentTime()) {
				delete(e.tokens, key)
			}
		}
		e.tokens[cacheKey] = teamsBotToken{token: token, expiresAt: expiresAt}
		e.mu.Unlock()
	}

	return token, nil
}

func teamsBotInvalidClient(raw []byte) bool {
	record, err := providers.ProviderJSONObject(raw, "Microsoft Teams Bot token")
	if err != nil {
		return false
	}
	code, _ := record["error"].(string)

	return code == "invalid_client"
}

// teamsBotErrorMessage pulls a readable message out of a Bot Connector
// (error.message) or Microsoft Entra (error_description) error body.
func teamsBotErrorMessage(raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	if record, err := providers.ProviderJSONObject([]byte(text), "Microsoft Teams Bot error"); err == nil {
		if nested, ok := record["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return firstLine(message)
			}
		}
		if message, ok := record["error_description"].(string); ok && strings.TrimSpace(message) != "" {
			return firstLine(message)
		}
	}
	if len(text) > 500 {
		text = text[:500]
	}

	return text
}

func firstLine(value string) string {
	line := strings.SplitN(strings.ReplaceAll(value, "\r\n", "\n"), "\n", 2)[0]

	return strings.TrimSpace(line)
}
