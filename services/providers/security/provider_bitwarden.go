package security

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

var bitwardenRegions = map[string]struct{ api, identity string }{
	"us": {api: "https://api.bitwarden.com", identity: "https://identity.bitwarden.com"},
	"eu": {api: "https://api.bitwarden.eu", identity: "https://identity.bitwarden.eu"},
}

type bitwardenCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Region       string `json:"region"`
}

// bitwardenExecutor implements the Bitwarden organization read actions.
type bitwardenExecutor struct {
	client *http.Client
	// apiURL and identityURL override the region endpoints in tests.
	apiURL      string
	identityURL string
}

func NewBitwardenExecutor() *bitwardenExecutor {
	return &bitwardenExecutor{client: http.DefaultClient}
}

func (e *bitwardenExecutor) regionAPI(region string) string {
	if e.apiURL != "" {
		return e.apiURL
	}

	return bitwardenRegions[region].api
}

func (e *bitwardenExecutor) regionIdentity(region string) string {
	if e.identityURL != "" {
		return e.identityURL
	}

	return bitwardenRegions[region].identity
}

func (e *bitwardenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readBitwardenCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bitwarden.list_collections", "bitwarden.list_groups", "bitwarden.list_members", "bitwarden.list_policies":
		entry := map[string][2]string{
			"bitwarden.list_collections": {"/public/collections", "collections"},
			"bitwarden.list_groups":      {"/public/groups", "groups"},
			"bitwarden.list_members":     {"/public/members", "members"},
			"bitwarden.list_policies":    {"/public/policies", "policies"},
		}[req.ActionID]
		path, field := entry[0], entry[1]
		query := url.Values{}
		if token := strings.TrimSpace(bitwardenString(req.Input["continuationToken"])); token != "" {
			query.Set("continuationToken", token)
		}
		payload, err := e.request(ctx, credential, path, "list "+field, query)
		if err != nil {
			return nil, err
		}
		record, err := bitwardenRecord(payload, "Bitwarden "+field)
		if err != nil {
			return nil, err
		}

		return map[string]any{field: bitwardenLooseArray(record["data"]), "continuationToken": bitwardenOptionalString(record["continuationToken"])}, nil
	case "bitwarden.get_collection", "bitwarden.get_group", "bitwarden.get_member":
		entry := map[string][2]string{
			"bitwarden.get_collection": {"/public/collections", "collection"},
			"bitwarden.get_group":      {"/public/groups", "group"},
			"bitwarden.get_member":     {"/public/members", "member"},
		}[req.ActionID]
		path, field := entry[0], entry[1]
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, path+"/"+url.PathEscape(id), "get "+field, nil)
		if err != nil {
			return nil, err
		}
		record, err := bitwardenRecord(payload, "Bitwarden "+field)
		if err != nil {
			return nil, err
		}

		return map[string]any{field: record}, nil
	case "bitwarden.get_group_member_ids", "bitwarden.get_member_group_ids":
		path, suffix, field := "/public/groups", "member-ids", "memberIds"
		if req.ActionID == "bitwarden.get_member_group_ids" {
			path, suffix, field = "/public/members", "group-ids", "groupIds"
		}
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, path+"/"+url.PathEscape(id)+"/"+suffix, "get "+field, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{field: bitwardenLooseArray(payload)}, nil
	case "bitwarden.list_events":
		query := url.Values{}
		for field, name := range map[string]string{
			"start": "start", "end": "end", "actingUserId": "actingUserId", "itemId": "itemId",
			"secretId": "secretId", "projectId": "projectId", "continuationToken": "continuationToken",
		} {
			if value := strings.TrimSpace(bitwardenString(req.Input[field])); value != "" {
				query.Set(name, value)
			}
		}
		payload, err := e.request(ctx, credential, "/public/events", "list events", query)
		if err != nil {
			return nil, err
		}
		record, err := bitwardenRecord(payload, "Bitwarden event list")
		if err != nil {
			return nil, err
		}

		return map[string]any{"events": bitwardenLooseArray(record["data"]), "continuationToken": bitwardenOptionalString(record["continuationToken"])}, nil
	case "bitwarden.get_policy":
		rawType := req.Input["type"]
		number, ok := rawType.(float64)
		if !ok || number != float64(int(number)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type is required")
		}
		payload, err := e.request(ctx, credential, "/public/policies/"+strconv.Itoa(int(number)), "get policy", nil)
		if err != nil {
			return nil, err
		}
		record, err := bitwardenRecord(payload, "Bitwarden policy")

		return map[string]any{"policy": record}, err
	case "bitwarden.get_subscription":
		payload, err := e.request(ctx, credential, "/public/organization/subscription", "get subscription", nil)
		if err != nil {
			return nil, err
		}

		return bitwardenRecord(payload, "Bitwarden subscription")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity exchanges the organization API key to prove the credential works.
func (e *bitwardenExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readBitwardenCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.token(ctx, parsed, true); err != nil {
		return "", err
	}

	return parsed.ClientID, nil
}

func readBitwardenCredential(credentials string) (bitwardenCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return bitwardenCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bitwarden Connection credential is required.")
	}
	var credential bitwardenCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return bitwardenCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Bitwarden Connection credential must be a JSON object.")
	}
	credential.Region = strings.ToLower(strings.TrimSpace(credential.Region))
	if credential.Region != "us" && credential.Region != "eu" {
		return bitwardenCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "region must be us or eu")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	if credential.ClientID == "" {
		return bitwardenCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientId is required")
	}
	if credential.ClientSecret == "" {
		return bitwardenCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "clientSecret is required")
	}

	return credential, nil
}

func (e *bitwardenExecutor) token(ctx context.Context, credential bitwardenCredential, validating bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.regionIdentity(credential.Region) + "/connect/token",
		Form: url.Values{
			"grant_type":    {"client_credentials"},
			"scope":         {"api.organization"},
			"client_id":     {credential.ClientID},
			"client_secret": {credential.ClientSecret},
		},
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", err
	}
	var payload map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return "", contract.Errorf(contract.ErrProviderRequest, "Bitwarden token exchange returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return "", bitwardenError(status, payload, validating)
	}
	accessToken, _ := payload["access_token"].(string)
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Bitwarden access token is missing")
	}

	return accessToken, nil
}

func (e *bitwardenExecutor) request(ctx context.Context, credential bitwardenCredential, path, operation string, query url.Values) (any, error) {
	token, err := e.token(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	target := e.regionAPI(credential.Region) + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + token},
	})
	if err != nil {
		return nil, err
	}
	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bitwarden %s returned invalid JSON", operation)
		}
	}
	if status < 200 || status >= 300 {
		return nil, bitwardenError(status, payload, false)
	}
	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Bitwarden %s returned an empty response", operation)
	}

	return payload, nil
}

func bitwardenError(status int, payload any, validating bool) error {
	record, _ := payload.(map[string]any)
	code, _ := record["error"].(string)
	message, _ := record["error_description"].(string)
	if message == "" {
		message, _ = record["message"].(string)
	}
	if message == "" {
		message = "Bitwarden request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if code == "invalid_client" {
		if validating {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(http.StatusConflict, message)
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func bitwardenRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response is invalid.", label)
	}

	return record, nil
}

func bitwardenLooseArray(value any) []any {
	if array, ok := value.([]any); ok {
		return array
	}

	return []any{}
}

func bitwardenString(value any) string {
	text, _ := value.(string)

	return text
}

func bitwardenOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}
