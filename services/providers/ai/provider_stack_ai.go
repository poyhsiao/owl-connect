package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const stackAiInferenceBaseURL = "https://stack-inference.com"

type stackAiCredential struct {
	APIKey         string `json:"apiKey"`
	OrganizationID string `json:"organizationId"`
	FlowID         string `json:"flowId"`
}

// stackAiExecutor implements the StackAI deployed-flow inference actions, the
// credential identity query, and the StackAI proxy.
type stackAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStackAiExecutor() *stackAiExecutor {
	return &stackAiExecutor{client: http.DefaultClient, baseURL: stackAiInferenceBaseURL}
}

func (e *stackAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readStackAiCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "stack_ai.run_flow":
		return e.runFlow(ctx, credential, req.Input)
	case "stack_ai.get_run_metadata":
		return e.getRunMetadata(ctx, credential, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the deployed flow metadata to prove the credential
// works, reporting the organization/flow pair.
func (e *stackAiExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readStackAiCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, parsed, http.MethodGet, stackAiRunMetadataPath(parsed), nil, nil, true); err != nil {
		return "", err
	}

	return "stack_ai:" + parsed.OrganizationID + "/" + parsed.FlowID, nil
}

func (e *stackAiExecutor) runFlow(ctx context.Context, credential stackAiCredential, input map[string]any) (any, error) {
	userID, err := providers.ProviderInputString(input, "userId")
	if err != nil {
		return nil, err
	}
	variables, _ := input["variables"].(map[string]any)
	if variables == nil {
		variables = map[string]any{}
	}
	payload, err := e.request(ctx, credential, http.MethodPost, stackAiRunPath(credential), nil, map[string]any{
		"user_id":   userID,
		"variables": variables,
	}, false)
	if err != nil {
		return nil, err
	}

	return stackAiNormalizeRunResult(payload), nil
}

func (e *stackAiExecutor) getRunMetadata(ctx context.Context, credential stackAiCredential, input map[string]any) (any, error) {
	runID, err := providers.ProviderInputString(input, "runId")
	if err != nil {
		return nil, err
	}
	query := url.Values{"run_id": {runID}}
	payload, err := e.request(ctx, credential, http.MethodGet, stackAiRunMetadataPath(credential), query, nil, false)
	if err != nil {
		return nil, err
	}

	return stackAiNormalizeRunMetadata(payload, runID), nil
}

func (e *stackAiExecutor) request(ctx context.Context, credential stackAiCredential, method, path string, query url.Values, body map[string]any, validate bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + credential.APIKey},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := stackAiPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, stackAiStatusError(status, payload, validate)
	}

	return payload, nil
}

func stackAiPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "StackAI returned invalid JSON.")
	}

	return payload, nil
}

func stackAiStatusError(status int, payload any, validate bool) error {
	message := stackAiErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("StackAI request failed with status %d", status)
	}
	if validate {
		switch status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusUnprocessableEntity:
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func stackAiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message := stackAiFirstNonEmptyString(record["message"], record["detail"], record["error"], record["error_message"]); message != "" {
		return message
	}
	nested, ok := record["error"].(map[string]any)
	if !ok {
		return ""
	}

	return stackAiFirstNonEmptyString(nested["message"], nested["detail"], nested["error"], nested["error_message"])
}

func stackAiNormalizeRunResult(payload any) map[string]any {
	source, ok := payload.(map[string]any)
	if !ok {
		source = map[string]any{"value": payload}
	}
	normalized := stackAiResolvePrimaryRecord(source)

	return map[string]any{
		"runId":  stackAiNullableString(stackAiFirstNonEmptyString(normalized["run_id"], normalized["runId"])),
		"status": stackAiNullableString(stackAiFirstNonEmptyString(normalized["status"])),
		"output": stackAiFirstValue(normalized["output"], normalized["result"], normalized["data"], normalized["response"], payload),
		"text":   stackAiNullableString(stackAiFirstNonEmptyString(normalized["text"], normalized["response"], normalized["message"])),
		"raw":    payload,
	}
}

func stackAiNormalizeRunMetadata(payload any, runID string) map[string]any {
	source, ok := payload.(map[string]any)
	if !ok {
		source = map[string]any{"value": payload}
	}
	normalized := stackAiResolvePrimaryRecord(source)
	resolvedRunID := stackAiFirstNonEmptyString(normalized["run_id"], normalized["runId"])
	if resolvedRunID == "" {
		resolvedRunID = runID
	}
	var usage any
	if value, ok := normalized["usage"].(map[string]any); ok {
		usage = value
	} else if value, ok := normalized["metrics"].(map[string]any); ok {
		usage = value
	}

	return map[string]any{
		"run": map[string]any{
			"runId":          resolvedRunID,
			"status":         stackAiNullableString(stackAiFirstNonEmptyString(normalized["status"])),
			"createdAt":      stackAiNullableString(stackAiFirstNonEmptyString(normalized["created_at"], normalized["createdAt"])),
			"finishedAt":     stackAiNullableString(stackAiFirstNonEmptyString(normalized["finished_at"], normalized["finishedAt"])),
			"userId":         stackAiNullableString(stackAiFirstNonEmptyString(normalized["user_id"], normalized["userId"])),
			"conversationId": stackAiNullableString(stackAiFirstNonEmptyString(normalized["conversation_id"], normalized["conversationId"])),
			"output":         stackAiFirstValue(normalized["output"], normalized["result"], normalized["data"], payload),
			"text":           stackAiNullableString(stackAiFirstNonEmptyString(normalized["text"], normalized["response"], normalized["message"])),
			"usage":          usage,
			"raw":            payload,
		},
	}
}

func stackAiResolvePrimaryRecord(record map[string]any) map[string]any {
	for _, key := range []string{"result", "data", "run"} {
		if nested, ok := record[key].(map[string]any); ok {
			return nested
		}
	}

	return record
}

func stackAiRunPath(credential stackAiCredential) string {
	return "/inference/v0/run/" + url.PathEscape(credential.OrganizationID) + "/" + url.PathEscape(credential.FlowID)
}

func stackAiRunMetadataPath(credential stackAiCredential) string {
	return stackAiRunPath(credential) + "/metadata"
}

func readStackAiCredential(credentials string) (stackAiCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return stackAiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The StackAI Connection credential is required.")
	}
	var credential stackAiCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return stackAiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The StackAI Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.OrganizationID = strings.TrimSpace(credential.OrganizationID)
	credential.FlowID = strings.TrimSpace(credential.FlowID)
	if credential.APIKey == "" {
		return stackAiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "apiKey is required")
	}
	if credential.OrganizationID == "" {
		return stackAiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "organizationId is required")
	}
	if credential.FlowID == "" {
		return stackAiCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "flowId is required")
	}

	return credential, nil
}

func stackAiFirstNonEmptyString(values ...any) string {
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return ""
}

func stackAiFirstValue(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

func stackAiNullableString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

// stackAiProxy forwards caller requests under the deployed flow run path with
// the stored bearer key.
type stackAiProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewStackAiProxy() *stackAiProxy {
	return &stackAiProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"user-agent": providers.ProviderUserAgent}
			},
		},
		baseURL: stackAiInferenceBaseURL,
	}
}

func (p *stackAiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readStackAiCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.baseURL + stackAiRunPath(credential),
		"apiKey":  credential.APIKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The StackAI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
