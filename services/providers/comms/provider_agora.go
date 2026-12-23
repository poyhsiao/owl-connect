package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const agoraAPIBaseURL = "https://api.agora.io"

type agoraCredential struct {
	CustomerID     string
	CustomerSecret string
}

// agoraExecutor implements the Agora Console project and usage actions, the
// project-list identity query, and the Agora proxy.
type agoraExecutor struct {
	client *http.Client
	apiURL string
}

func NewAgoraExecutor() *agoraExecutor {
	return &agoraExecutor{client: http.DefaultClient, apiURL: agoraAPIBaseURL}
}

func (e *agoraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readAgoraCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "agora.list_projects":
		payload, err := e.request(ctx, credential, http.MethodGet, "/dev/v1/projects", nil, nil, false)
		if err != nil {
			return nil, err
		}
		projects, err := agoraProjectList(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"projects": projects}, nil
	case "agora.get_project":
		projectID, err := agoraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		name, err := agoraRequiredString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		query := url.Values{"id": {projectID}, "name": {name}}
		payload, err := e.request(ctx, credential, http.MethodGet, "/dev/v1/project", query, nil, false)
		if err != nil {
			return nil, err
		}
		projects, err := agoraProjectList(payload)
		if err != nil {
			return nil, err
		}
		if len(projects) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agora project response did not include a project")
		}

		return map[string]any{"project": projects[0]}, nil
	case "agora.create_project":
		name, err := agoraRequiredString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"name": name}
		if enable, ok := req.Input["enableCertificate"].(bool); ok {
			body["enable_sign_key"] = enable
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/dev/v1/project", nil, body, false)
		if err != nil {
			return nil, err
		}
		project, err := agoraProjectPayload(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"project": project}, nil
	case "agora.update_project_status":
		projectID, err := agoraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		status, err := agoraRequiredInteger(req.Input, "status")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/dev/v1/project_status", nil, map[string]any{
			"id": projectID, "status": status,
		}, false)
		if err != nil {
			return nil, err
		}
		project, err := agoraProjectPayload(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"project": project}, nil
	case "agora.set_primary_certificate":
		projectID, err := agoraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		enable, ok := req.Input["enable"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "enable is required")
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/dev/v1/signkey", nil, map[string]any{
			"id": projectID, "enable": enable,
		}, false)
		if err != nil {
			return nil, err
		}

		return agoraCertificateProject(payload)
	case "agora.reset_primary_certificate":
		projectID, err := agoraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, http.MethodPost, "/dev/v1/reset_signkey", nil, map[string]any{
			"id": projectID,
		}, false)
		if err != nil {
			return nil, err
		}

		return agoraCertificateProject(payload)
	case "agora.get_project_usage":
		projectID, err := agoraRequiredString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		fromDate, err := agoraRequiredString(req.Input, "fromDate")
		if err != nil {
			return nil, err
		}
		toDate, err := agoraRequiredString(req.Input, "toDate")
		if err != nil {
			return nil, err
		}
		business, err := agoraRequiredString(req.Input, "business")
		if err != nil {
			return nil, err
		}
		query := url.Values{"project_id": {projectID}, "from_date": {fromDate}, "to_date": {toDate}, "business": {business}}
		payload, err := e.request(ctx, credential, http.MethodGet, "/dev/v3/usage", query, nil, false)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agora usage response is missing usages")
		}
		rawUsages, ok := record["usages"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agora usage response is missing usages")
		}
		usages := make([]any, 0, len(rawUsages))
		for _, rawUsage := range rawUsages {
			usage, err := agoraUsageRecord(rawUsage)
			if err != nil {
				return nil, err
			}
			usages = append(usages, usage)
		}
		meta, _ := record["meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}

		return map[string]any{"meta": meta, "usages": usages}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity lists projects to prove the Customer ID and Secret work.
func (e *agoraExecutor) QueryIdentity(ctx context.Context, credentials string) (string, error) {
	credential, err := readAgoraCredential(credentials)
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, credential, http.MethodGet, "/dev/v1/projects", nil, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := agoraProjectList(payload); err != nil {
		return "", err
	}

	return "agora:" + credential.CustomerID, nil
}

func readAgoraCredential(credentials string) (agoraCredential, error) {
	secret, err := providers.ParseAPIKeyCredential(credentials, "Agora")
	if err != nil {
		return agoraCredential{}, err
	}
	var extra struct {
		CustomerID string `json:"customerId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return agoraCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Agora Connection credential must be JSON with an apiKey.")
	}
	customerID := strings.TrimSpace(extra.CustomerID)
	if customerID == "" {
		return agoraCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Agora Connection credential needs customerId.")
	}

	return agoraCredential{CustomerID: customerID, CustomerSecret: secret}, nil
}

func agoraAuthorization(credential agoraCredential) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.CustomerID+":"+credential.CustomerSecret))
}

func (e *agoraExecutor) request(ctx context.Context, credential agoraCredential, method, path string, query url.Values, body map[string]any, validate bool) (any, error) {
	target := strings.TrimRight(e.apiURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": agoraAuthorization(credential)},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.CustomerSecret)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		if validate {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "Agora rejected the Customer ID or Customer Secret")
		}

		return nil, providers.ProviderStatusError(status, "Agora authentication failed")
	}
	if status < 200 || status >= 300 {
		message := agoraErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("Agora request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, credential.CustomerSecret))
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora returned invalid JSON")
	}

	return payload, nil
}

func agoraErrorMessage(raw []byte) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	message, _ := record["message"].(string)

	return strings.TrimSpace(message)
}

func agoraRequiredString(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(value), nil
}

func agoraRequiredInteger(input map[string]any, name string) (int64, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}

	return int64(value), nil
}

func agoraProjectList(payload any) ([]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora projects response is missing projects")
	}
	projects, ok := record["projects"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora projects response is missing projects")
	}
	normalized := make([]any, 0, len(projects))
	for _, project := range projects {
		value, err := agoraProject(project)
		if err != nil {
			return nil, err
		}
		normalized = append(normalized, value)
	}

	return normalized, nil
}

func agoraProjectPayload(payload any) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	project, ok := record["project"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora project response is missing project")
	}

	return agoraProject(project)
}

func agoraCertificateProject(payload any) (map[string]any, error) {
	record, _ := payload.(map[string]any)
	project, ok := record["project"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora project response is missing project")
	}
	normalized, err := agoraProject(project)
	if err != nil {
		return nil, err
	}
	var certificate any
	if text := agoraOptionalString(project["sign_key"]); text != nil {
		certificate = *text
	}

	return map[string]any{"project": normalized, "certificate": certificate}, nil
}

func agoraProject(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora project item is invalid")
	}
	id := agoraOptionalString(record["id"])
	if id == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora project response is missing id")
	}

	return map[string]any{
		"id":              *id,
		"name":            agoraNullableString(record["name"]),
		"appId":           agoraNullableString(record["vendor_key"]),
		"recordingServer": agoraNullableString(record["recording_server"]),
		"status":          agoraNullableInteger(record["status"]),
		"created":         agoraNullableInteger(record["created"]),
	}, nil
}

func agoraUsageRecord(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora usage record is invalid")
	}
	usage, ok := record["usage"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora usage record is missing usage")
	}
	var date any
	if text := agoraOptionalString(record["date"]); text != nil {
		date = *text
	} else if integer := agoraNullableInteger(record["date"]); integer != nil {
		date = integer
	} else {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Agora usage record is missing date")
	}

	return map[string]any{"date": date, "usage": usage, "raw": record}, nil
}

func agoraOptionalString(value any) *string {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return &text
}

func agoraNullableString(value any) any {
	if text := agoraOptionalString(value); text != nil {
		return *text
	}

	return nil
}

func agoraNullableInteger(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return nil
	}

	return int64(number)
}

type agoraProxy struct {
	executor *agoraExecutor
}

func NewAgoraProxy() *agoraProxy {
	return &agoraProxy{executor: NewAgoraExecutor()}
}

// Proxy forwards a caller request to Agora with Basic auth built from the
// Customer ID and Customer Secret.
func (p *agoraProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAgoraCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": credential.CustomerSecret})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Agora Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(string) (string, string) {
			return "Authorization", agoraAuthorization(credential)
		},
	}

	return forward.Proxy(ctx, req)
}
