package comms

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

const saperlyBaseURL = "https://api.saperly.com"

type saperlyEndpoint struct {
	name       string
	method     string
	path       string
	pathKeys   []string
	queryKeys  []string
	outputKind string
}

var saperlyEndpoints = []saperlyEndpoint{
	{"health", http.MethodGet, "/health", []string{}, []string{}, "object"},
	{"list_workspace_members", http.MethodGet, "/workspaces/{slug}/members", []string{"slug"}, []string{}, "list"},
	{"list_workspace_keys", http.MethodGet, "/workspaces/{slug}/api-tokens", []string{"slug"}, []string{}, "list"},
	{"create_workspace_key", http.MethodPost, "/workspaces/{slug}/api-tokens", []string{"slug"}, []string{}, "object"},
	{"list_workspace_webhooks", http.MethodGet, "/workspaces/{slug}/webhooks", []string{"slug"}, []string{}, "list"},
	{"create_workspace_webhook", http.MethodPost, "/workspaces/{slug}/webhooks", []string{"slug"}, []string{}, "object"},
	{"list_webhook_deliveries", http.MethodGet, "/workspaces/{slug}/webhooks/{webhookId}/deliveries", []string{"slug", "webhookId"}, []string{}, "list"},
	{"list_workspace_audit_events", http.MethodGet, "/workspaces/{slug}/audit-events", []string{"slug"}, []string{}, "list"},
	{"revoke_workspace_key", http.MethodPost, "/workspaces/{slug}/api-tokens/{tokenId}/revoke", []string{"slug", "tokenId"}, []string{}, "object"},
	{"send_workspace_invitation", http.MethodPost, "/workspaces/{slug}/invitations", []string{"slug"}, []string{}, "object"},
	{"ask_assistant", http.MethodPost, "/assistant/answer", []string{}, []string{}, "object"},
	{"list_numbers", http.MethodGet, "/numbers", []string{}, []string{}, "list"},
	{"provision_number", http.MethodPost, "/numbers", []string{}, []string{}, "object"},
	{"get_number", http.MethodGet, "/numbers/{id}", []string{"id"}, []string{}, "object"},
	{"release_number", http.MethodPost, "/numbers/{id}/release", []string{"id"}, []string{}, "object"},
	{"assign_connection", http.MethodPost, "/numbers/{id}/connection", []string{"id"}, []string{}, "object"},
	{"set_number_webhook", http.MethodPost, "/numbers/{id}/webhook", []string{"id"}, []string{}, "object"},
	{"set_sms_sender", http.MethodPost, "/numbers/{id}/sms-sender", []string{"id"}, []string{}, "object"},
	{"set_caller_id", http.MethodPost, "/numbers/{id}/caller-id", []string{"id"}, []string{}, "object"},
	{"list_connections", http.MethodGet, "/connections", []string{}, []string{}, "list"},
	{"create_connection", http.MethodPost, "/connections", []string{}, []string{}, "object"},
	{"get_connection", http.MethodGet, "/connections/{id}", []string{"id"}, []string{}, "object"},
	{"update_connection", http.MethodPatch, "/connections/{id}", []string{"id"}, []string{}, "object"},
	{"delete_connection", http.MethodDelete, "/connections/{id}", []string{"id"}, []string{}, "object"},
	{"send_message", http.MethodPost, "/messages", []string{}, []string{}, "object"},
	{"list_messages", http.MethodGet, "/messages", []string{}, []string{"numberId"}, "list"},
	{"place_call", http.MethodPost, "/calls", []string{}, []string{}, "object"},
	{"list_calls", http.MethodGet, "/calls", []string{}, []string{}, "list"},
	{"end_call", http.MethodPost, "/calls/{id}/end", []string{"id"}, []string{}, "object"},
	{"transfer_call", http.MethodPost, "/calls/{id}/transfer", []string{"id"}, []string{}, "object"},
	{"get_call", http.MethodGet, "/calls/{id}", []string{"id"}, []string{}, "object"},
	{"get_recording", http.MethodGet, "/calls/{id}/recording", []string{"id"}, []string{}, "recording"},
	{"get_transcript", http.MethodGet, "/calls/{id}/transcript", []string{"id"}, []string{}, "transcript"},
	{"list_voices", http.MethodGet, "/voices", []string{}, []string{"language"}, "list"},
	{"list_custom_voices", http.MethodGet, "/custom-voices", []string{}, []string{}, "list"},
	{"create_custom_voice", http.MethodPost, "/custom-voices", []string{}, []string{}, "object"},
	{"get_custom_voice", http.MethodGet, "/custom-voices/{id}", []string{"id"}, []string{}, "object"},
	{"delete_custom_voice", http.MethodDelete, "/custom-voices/{id}", []string{"id"}, []string{}, "object"},
	{"list_languages", http.MethodGet, "/languages", []string{}, []string{}, "list"},
	{"get_usage", http.MethodGet, "/usage", []string{}, []string{"since"}, "object"},
	{"list_consent", http.MethodGet, "/consent", []string{}, []string{}, "list"},
	{"record_consent", http.MethodPost, "/consent", []string{}, []string{}, "object"},
	{"revoke_consent", http.MethodPost, "/consent/revoke", []string{}, []string{}, "object"},
	{"check_consent", http.MethodGet, "/consent/check", []string{}, []string{"numberId", "peerNumber"}, "object"},
	{"get_price_quote", http.MethodGet, "/pricing/quote", []string{}, []string{"country", "numberType"}, "object"},
	{"list_keys", http.MethodGet, "/api-tokens", []string{}, []string{}, "list"},
	{"mint_key", http.MethodPost, "/api-tokens", []string{}, []string{}, "object"},
	{"revoke_key", http.MethodPost, "/api-tokens/{id}/revoke", []string{"id"}, []string{}, "object"},
}

type saperlyExecutor struct {
	client       *http.Client
	sourceClient *http.Client
	baseURL      string
}

func NewSaperlyExecutor() *saperlyExecutor {
	return &saperlyExecutor{client: http.DefaultClient, sourceClient: http.DefaultClient, baseURL: saperlyBaseURL}
}

func (e *saperlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "saperly.")
	endpoint, ok := saperlyEndpointByName(action)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Saperly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	pathname := endpoint.path
	for _, key := range endpoint.pathKeys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		value = strings.TrimSpace(value)
		if value == "." || value == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot path segment.", key)
		}
		pathname = strings.Replace(pathname, "{"+key+"}", url.PathEscape(value), 1)
	}
	query := url.Values{}
	for _, key := range endpoint.queryKeys {
		if input[key] != nil {
			query.Set(key, providers.ProviderStringOrEmpty(input[key]))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + pathname
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "Bearer " + secret,
		"accept":        "application/json",
	}
	if idempotencyKey := providers.ProviderOptionalString(input, "idempotencyKey"); idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	call := providers.ProviderCall{Method: endpoint.method, URL: target, Headers: headers}
	if endpoint.name == "create_custom_voice" {
		sourceClient := e.sourceClient
		if sourceClient == nil {
			sourceClient = e.client
		}
		multipart, err := saperlyCustomVoiceBody(ctx, sourceClient, input)
		if err != nil {
			return nil, err
		}
		call.Multipart = multipart
	} else if endpoint.method != http.MethodGet {
		body := make(map[string]any)
		for key, value := range input {
			if key == "idempotencyKey" || saperlyContains(endpoint.pathKeys, key) || saperlyContains(endpoint.queryKeys, key) {
				continue
			}
			body[key] = value
		}
		call.Body = body
		headers["content-type"] = "application/json"
	}

	client := e.client
	if endpoint.outputKind == "recording" {
		noRedirect := *e.client
		noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &noRedirect
	}
	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if endpoint.outputKind == "recording" && status == http.StatusFound {
		location := responseHeader.Get("Location")
		downloadURL, err := url.Parse(location)
		if err != nil || (downloadURL.Scheme != "https" && downloadURL.Scheme != "http") {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Saperly recording URL is invalid."), secret)
		}
		base, err := url.Parse(target)
		if err == nil {
			downloadURL = base.ResolveReference(downloadURL)
		}
		return map[string]any{"downloadUrl": downloadURL.String()}, nil
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(saperlyUpstreamError(raw, status), secret)
	}
	if endpoint.outputKind == "transcript" {
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"transcript": value}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if endpoint.outputKind == "list" {
		items, ok := value.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Saperly response must be an array."), secret)
		}
		return map[string]any{"items": items}, nil
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Saperly response must be an object."), secret)
	}
	return value, nil
}

func saperlyEndpointByName(name string) (saperlyEndpoint, bool) {
	for _, endpoint := range saperlyEndpoints {
		if endpoint.name == name {
			return endpoint, true
		}
	}
	return saperlyEndpoint{}, false
}

func saperlyContains(keys []string, key string) bool {
	for _, item := range keys {
		if item == key {
			return true
		}
	}
	return false
}

func saperlyUpstreamError(raw []byte, status int) error {
	message := providers.ProviderExtractErrorMessage(raw)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	tag := providers.ProviderOptionalString(payload, "_tag")
	reason := providers.ProviderOptionalString(payload, "reason")
	if reason == "" {
		reason = providers.ProviderOptionalString(payload, "message")
	}
	detail := strings.TrimSpace(strings.Join([]string{tag, reason}, ": "))
	if detail == "" {
		detail = message
	}
	if detail == "" {
		detail = "Saperly request failed"
	}
	return providers.ProviderStatusError(status, "Saperly request failed ("+strconv.Itoa(status)+"): "+detail)
}

func saperlyCustomVoiceBody(ctx context.Context, client *http.Client, input map[string]any) (*providers.MultipartBody, error) {
	audioURL, err := providers.ProviderInputString(input, "audioUrl")
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(audioURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "audioUrl must be an absolute HTTP or HTTPS URL.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "audioUrl must target a public host.")
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{Method: http.MethodGet, URL: audioURL})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Cannot download audioUrl.")
	}
	body := &providers.MultipartBody{}
	for _, key := range []string{"name", "language", "gender"} {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		body.Parts = append(body.Parts, providers.MultipartPart{Name: key, Content: []byte(value)})
	}
	filename := providers.ProviderOptionalString(input, "fileName")
	if filename == "" {
		segments := strings.Split(strings.TrimRight(parsed.Path, "/"), "/")
		filename = segments[len(segments)-1]
	}
	if filename == "" {
		filename = "sample"
	}
	body.Parts = append(body.Parts, providers.MultipartPart{
		Name: "audio", FileName: filename, ContentType: "application/octet-stream", Content: raw,
	})
	return body, nil
}
