package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	hotjarAPIBaseURL = "https://api.hotjar.io"
	hotjarTokenPath  = "/v1/oauth/token"
)

type hotjarCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// hotjarExecutor implements Hotjar's survey, survey-response, and user-lookup
// actions, plus the OAuth client-credentials token exchange they share.
type hotjarExecutor struct {
	client   *http.Client
	apiURL   string
	tokenURL string
}

func NewHotjarExecutor() *hotjarExecutor {
	return &hotjarExecutor{client: http.DefaultClient, apiURL: hotjarAPIBaseURL, tokenURL: hotjarAPIBaseURL + hotjarTokenPath}
}

func (e *hotjarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readHotjarCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := e.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "hotjar.list_surveys":
		siteID, err := providers.ProviderInputString(req.Input, "siteId")
		if err != nil {
			return nil, err
		}
		query, err := hotjarListQuery(req.Input, true)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, token, http.MethodGet, "/v1/sites/"+url.PathEscape(siteID)+"/surveys", query, nil, "list surveys")
		if err != nil {
			return nil, err
		}
		results, nextCursor, err := hotjarPage(payload, "survey list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"surveys": results, "nextCursor": nextCursor}, nil
	case "hotjar.get_survey":
		siteID, err := providers.ProviderInputString(req.Input, "siteId")
		if err != nil {
			return nil, err
		}
		surveyID, err := providers.ProviderInputString(req.Input, "surveyId")
		if err != nil {
			return nil, err
		}
		path := "/v1/sites/" + url.PathEscape(siteID) + "/surveys/" + url.PathEscape(surveyID)
		payload, err := e.request(ctx, token, http.MethodGet, path, nil, nil, "get survey")
		if err != nil {
			return nil, err
		}
		survey, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hotjar get survey returned an invalid response.")
		}
		return map[string]any{"survey": survey}, nil
	case "hotjar.list_survey_responses":
		siteID, err := providers.ProviderInputString(req.Input, "siteId")
		if err != nil {
			return nil, err
		}
		surveyID, err := providers.ProviderInputString(req.Input, "surveyId")
		if err != nil {
			return nil, err
		}
		query, err := hotjarListQuery(req.Input, false)
		if err != nil {
			return nil, err
		}
		path := "/v1/sites/" + url.PathEscape(siteID) + "/surveys/" + url.PathEscape(surveyID) + "/responses"
		payload, err := e.request(ctx, token, http.MethodGet, path, query, nil, "list survey responses")
		if err != nil {
			return nil, err
		}
		results, nextCursor, err := hotjarPage(payload, "survey response list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"responses": results, "nextCursor": nextCursor}, nil
	case "hotjar.submit_user_lookup":
		organizationID, err := providers.ProviderInputString(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		deleteAllHits, ok := req.Input["deleteAllHits"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "deleteAllHits is required")
		}
		if err := hotjarValidateUserLookup(req.Input); err != nil {
			return nil, err
		}
		siteUserIDs, err := hotjarOptionalStringRecord(req.Input["dataSubjectSiteIdToUserIdMap"])
		if err != nil {
			return nil, err
		}
		body := map[string]any{"delete_all_hits": deleteAllHits}
		if email := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "dataSubjectEmail")); email != "" {
			body["data_subject_email"] = email
		}
		if siteUserIDs != nil {
			body["data_subject_site_id_to_user_id_map"] = siteUserIDs
		}
		path := "/v1/organizations/" + url.PathEscape(organizationID) + "/user-lookup"
		if _, err := e.request(ctx, token, http.MethodPost, path, nil, body, "submit user lookup"); err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readHotjarCredential(credentials string) (hotjarCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return hotjarCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Hotjar Connection credential is required.")
	}
	var credential hotjarCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return hotjarCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Hotjar Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" || credential.ClientSecret == "" {
		return hotjarCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Hotjar Connection credential needs clientId and clientSecret.")
	}

	return credential, nil
}

func (e *hotjarExecutor) accessToken(ctx context.Context, credential hotjarCredential, validate bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.tokenURL,
		Form: url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {credential.ClientID},
			"client_secret": {credential.ClientSecret},
		},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", err
	}
	payload, valid := hotjarPayload(raw)
	if status < 200 || status >= 300 {
		return "", hotjarError(status, payload, "access token exchange", validate)
	}
	if !valid {
		return "", contract.Errorf(contract.ErrProviderRequest, "Hotjar access token response is invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Hotjar access token response must be an object.")
	}
	token, _ := record["access_token"].(string)
	if strings.TrimSpace(token) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Hotjar access token is missing.")
	}

	return strings.TrimSpace(token), nil
}

func (e *hotjarExecutor) request(ctx context.Context, token, method, path string, query url.Values, body map[string]any, operation string) (any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token},
	})
	if err != nil {
		return nil, err
	}
	payload, valid := hotjarPayload(raw)
	if status < 200 || status >= 300 {
		return nil, hotjarError(status, payload, operation, false)
	}
	if !valid {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hotjar %s returned malformed JSON.", operation)
	}

	return payload, nil
}

func hotjarListQuery(input map[string]any, withQuestions bool) (url.Values, error) {
	query := url.Values{}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "cursor")); cursor != "" {
		query.Set("cursor", cursor)
	}
	if withQuestions {
		if value, ok := input["withQuestions"].(bool); ok {
			query.Set("with_questions", strconv.FormatBool(value))
		}
	}

	return query, nil
}

// hotjarPayload decodes an upstream body. valid is false when a non-empty body
// is not JSON; the raw text is returned so an error response can still surface
// its message.
func hotjarPayload(raw []byte) (payload any, valid bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, true
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text, false
	}

	return payload, true
}

func hotjarPage(payload any, label string) ([]any, any, error) {
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Hotjar %s returned an invalid response.", label)
	}
	results, ok := body["results"].([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Hotjar %s response is missing results.", label)
	}
	var nextCursor any
	if value := body["next_cursor"]; value != nil {
		text, ok := value.(string)
		if !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Hotjar %s response has an invalid next_cursor.", label)
		}
		nextCursor = text
	}

	return results, nextCursor, nil
}

func hotjarValidateUserLookup(input map[string]any) error {
	if input["dataSubjectEmail"] != nil {
		return nil
	}
	if mapping, ok := input["dataSubjectSiteIdToUserIdMap"].(map[string]any); ok && len(mapping) > 0 {
		return nil
	}

	return contract.Errorf(contract.ErrInvalidInput, "At least one of dataSubjectEmail or dataSubjectSiteIdToUserIdMap is required.")
}

func hotjarOptionalStringRecord(value any) (map[string]string, error) {
	if value == nil {
		return nil, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "dataSubjectSiteIdToUserIdMap must be an object")
	}
	out := make(map[string]string, len(record))
	for key, child := range record {
		text, ok := child.(string)
		text = strings.TrimSpace(text)
		if !ok || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", "dataSubjectSiteIdToUserIdMap."+key)
		}
		out[key] = text
	}

	return out, nil
}

func hotjarError(status int, payload any, operation string, validate bool) error {
	message := hotjarErrorMessage(payload)
	if message == "" {
		message = "Hotjar " + operation + " failed with status " + strconv.Itoa(status) + "."
	}
	if validate && (status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func hotjarErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"msg", "error_description", "message", "error", "code"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

// hotjarProxy mints a Hotjar access token and forwards the caller's request to
// the Hotjar API through the bounded generic proxy.
type hotjarProxy struct {
	executor *hotjarExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewHotjarProxy() *hotjarProxy {
	return &hotjarProxy{
		executor: NewHotjarExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
}

func (p *hotjarProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readHotjarCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Hotjar Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
