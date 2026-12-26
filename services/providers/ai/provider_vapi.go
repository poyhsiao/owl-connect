package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vapiAPIBaseURL = "https://api.vapi.ai"

type vapiSpec struct {
	method   string
	path     string
	pathKeys []string
	output   string // "single:<key>", "array:<key>,<candidates>", "paginated:<key>,<candidates>", "analytics", "details", "tool_test"
	defaults map[string]any
	aliases  map[string]string
}

var vapiTimestampAliases = map[string]string{
	"created_at_ge": "createdAtGe", "created_at_gt": "createdAtGt", "created_at_le": "createdAtLe", "created_at_lt": "createdAtLt",
	"updated_at_ge": "updatedAtGe", "updated_at_gt": "updatedAtGt", "updated_at_le": "updatedAtLe", "updated_at_lt": "updatedAtLt",
}

func vapiAliases(extra map[string]string) map[string]string {
	out := make(map[string]string, len(extra)+len(vapiTimestampAliases))
	for key, value := range vapiTimestampAliases {
		out[key] = value
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}

var (
	vapiAssistantAliases = map[string]string{
		"server_url": "serverUrl", "first_message": "firstMessage", "hipaa_enabled": "hipaaEnabled",
		"credential_ids": "credentialIds", "client_messages": "clientMessages", "server_messages": "serverMessages",
		"background_sound": "backgroundSound", "end_call_message": "endCallMessage", "end_call_phrases": "endCallPhrases",
		"server_url_secret": "serverUrlSecret", "voicemail_message": "voicemailMessage", "first_message_mode": "firstMessageMode",
		"backchannel_enabled": "backchannelEnabled", "max_duration_seconds": "maxDurationSeconds",
		"response_delay_seconds": "responseDelaySeconds", "silence_timeout_seconds": "silenceTimeoutSeconds",
		"llm_request_delay_seconds": "llmRequestDelaySeconds", "background_denoising_enabled": "backgroundDenoisingEnabled",
		"model_output_in_messages_enabled": "modelOutputInMessagesEnabled", "num_words_to_interrupt_assistant": "numWordsToInterruptAssistant",
	}
	vapiListChatsAliases = vapiAliases(map[string]string{
		"squad_id": "squadId", "session_id": "sessionId", "sort_order": "sortOrder",
		"assistant_id": "assistantId", "assistant_id_any": "assistantIdAny", "previous_chat_id": "previousChatId",
	})
	vapiMonitoringAliases       = vapiAliases(map[string]string{"monitor_id": "monitorId", "sort_order": "sortOrder"})
	vapiProviderResourceAliases = vapiAliases(map[string]string{"resource_name": "resourceName", "resource_id": "resourceId", "sort_order": "sortOrder"})
	vapiPhoneNumberAliases      = vapiAliases(map[string]string{
		"sip_uri": "sipUri", "squad_id": "squadId", "sms_enabled": "smsEnabled", "workflow_id": "workflowId",
		"assistant_id": "assistantId", "credential_id": "credentialId", "twilio_api_key": "twilioApiKey",
		"twilio_api_secret": "twilioApiSecret", "twilio_auth_token": "twilioAuthToken", "twilio_account_sid": "twilioAccountSid",
		"number_desired_area_code": "numberDesiredAreaCode", "number_e164_check_enabled": "numberE164CheckEnabled",
		"fallback_destination": "fallbackDestination",
	})
	vapiEvalAliases = vapiAliases(map[string]string{"sort_order": "sortOrder"})
)

var vapiActions = map[string]vapiSpec{
	"list_assistants":          {http.MethodGet, "/assistant", nil, "array:assistants", nil, nil},
	"create_assistant":         {http.MethodPost, "/assistant", nil, "single:assistant", nil, nil},
	"get_assistant":            {http.MethodGet, "/assistant/{id}", []string{"id"}, "single:assistant", nil, nil},
	"update_assistant":         {http.MethodPatch, "/assistant/{id}", []string{"id"}, "single:assistant", nil, vapiAssistantAliases},
	"list_calls":               {http.MethodGet, "/call", nil, "array:calls", nil, nil},
	"get_call":                 {http.MethodGet, "/call/{id}", []string{"id"}, "single:call", nil, nil},
	"delete_call":              {http.MethodDelete, "/call/{id}", []string{"id"}, "single:call", nil, nil},
	"list_chats":               {http.MethodGet, "/chat", nil, "paginated:chats,chats,results", nil, vapiListChatsAliases},
	"get_chat":                 {http.MethodGet, "/chat/{id}", []string{"id"}, "single:chat", nil, nil},
	"delete_chat":              {http.MethodDelete, "/chat/{id}", []string{"id"}, "single:chat", nil, nil},
	"create_openai_chat":       {http.MethodPost, "/chat/responses", nil, "single:response", nil, nil},
	"create_analytics_query":   {http.MethodPost, "/analytics", nil, "analytics", nil, nil},
	"create_eval":              {http.MethodPost, "/eval", nil, "single:eval", nil, nil},
	"get_eval":                 {http.MethodGet, "/eval/{id}", []string{"id"}, "single:eval", nil, nil},
	"update_eval":              {http.MethodPatch, "/eval/{id}", []string{"id"}, "single:eval", nil, nil},
	"delete_eval":              {http.MethodDelete, "/eval/{id}", []string{"id"}, "single:eval", nil, nil},
	"delete_eval_run":          {http.MethodDelete, "/eval/run/{id}", []string{"id"}, "details", nil, nil},
	"list_evals":               {http.MethodGet, "/eval", nil, "paginated:evals,results,evals", nil, vapiEvalAliases},
	"get_file":                 {http.MethodGet, "/file/{id}", []string{"id"}, "single:file", nil, nil},
	"upload_file":              {http.MethodPost, "/file", nil, "single:file", nil, nil},
	"list_monitoring_policies": {http.MethodGet, "/monitoring/policy", nil, "array:policies,policies,results", nil, vapiMonitoringAliases},
	"create_policy":            {http.MethodPost, "/monitoring/policy", nil, "single:policy", nil, nil},
	"list_provider_resources":  {http.MethodGet, "/provider/{provider}/{resourceName}", []string{"provider", "resourceName"}, "paginated:providerResources,results,providerResources", nil, vapiProviderResourceAliases},
	"create_provider_resource": {http.MethodPost, "/provider/{provider}/{resourceName}", []string{"provider", "resourceName"}, "single:providerResource",
		map[string]any{"provider": "11labs", "resourceName": "pronunciation-dictionary"}, map[string]string{"resource_name": "resourceName"}},
	"list_phone_numbers":       {http.MethodGet, "/phone-number", nil, "array:phoneNumbers,phoneNumbers,phone_numbers", nil, nil},
	"create_phone_number":      {http.MethodPost, "/phone-number", nil, "single:phoneNumber", nil, vapiPhoneNumberAliases},
	"update_phone_number":      {http.MethodPatch, "/phone-number/{id}", []string{"id"}, "single:phoneNumber", nil, vapiPhoneNumberAliases},
	"delete_phone_number":      {http.MethodDelete, "/phone-number/{id}", []string{"id"}, "single:phoneNumber", nil, nil},
	"list_structured_outputs":  {http.MethodGet, "/structured-output", nil, "paginated:structuredOutputs,results,structuredOutputs", nil, nil},
	"list_insights":            {http.MethodGet, "/reporting/insight", nil, "paginated:insights,results,insights", nil, nil},
	"update_insight":           {http.MethodPatch, "/reporting/insight/{id}", []string{"id"}, "single:insight", nil, nil},
	"create_scorecard":         {http.MethodPost, "/observability/scorecard", nil, "single:scorecard", nil, nil},
	"list_scorecards":          {http.MethodGet, "/observability/scorecard", nil, "paginated:scorecards,results,scorecards", nil, nil},
	"create_session":           {http.MethodPost, "/session", nil, "single:session", nil, nil},
	"list_sessions":            {http.MethodGet, "/session", nil, "paginated:sessions,results,sessions", nil, nil},
	"get_tool":                 {http.MethodGet, "/tool/{id}", []string{"id"}, "single:tool", nil, nil},
	"update_tool":              {http.MethodPatch, "/tool/{id}", []string{"id"}, "single:tool", nil, nil},
	"test_code_tool_execution": {http.MethodPost, "/tool/test", nil, "tool_test", nil, nil},
}

type vapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVapiExecutor() *vapiExecutor {
	return &vapiExecutor{client: http.DefaultClient, baseURL: vapiAPIBaseURL}
}

func (e *vapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Vapi", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "vapi.")
	spec, ok := vapiActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	input = vapiApplyAliases(input, spec.aliases)
	for key, value := range spec.defaults {
		if _, exists := input[key]; !exists {
			input[key] = value
		}
	}

	path, reserved, err := vapiRenderPath(spec.path, input, spec.pathKeys)
	if err != nil {
		return nil, err
	}
	if action == "create_openai_chat" {
		if err := vapiValidateOpenAIChat(input); err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	var body map[string]any
	var multipart *providers.MultipartBody
	if spec.method == http.MethodGet || spec.method == http.MethodDelete {
		for key, value := range input {
			if !reserved[key] && value != nil {
				vapiAddQuery(query, key, value)
			}
		}
	} else if action == "upload_file" {
		multipart, err = vapiUploadBody(input)
		if err != nil {
			return nil, err
		}
	} else {
		body = map[string]any{}
		for key, value := range input {
			if !reserved[key] && value != nil {
				body[key] = value
			}
		}
	}

	var payload any
	if multipart != nil {
		raw, status, callErr := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:    spec.method,
			URL:       providers.ProviderURL(e.baseURL, path, query),
			Multipart: multipart,
			Headers:   map[string]string{auth.HeaderName: auth.HeaderValue},
		})
		if callErr != nil {
			return nil, providers.ProviderRedactError(callErr, secret)
		}
		if status < 200 || status >= 300 {
			message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
			if message == "" {
				message = "Vapi request failed"
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		payload, err = providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
	} else {
		payload, err = providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Vapi", providers.JSONAPIRequest{
			Method:  spec.method,
			BaseURL: e.baseURL,
			Path:    path,
			Query:   query,
			Body:    body,
		})
		if err != nil {
			return nil, err
		}
	}
	return vapiNormalizeResponse(payload, spec.output), nil
}

func vapiRenderPath(template string, input map[string]any, keys []string) (string, map[string]bool, error) {
	path := template
	reserved := map[string]bool{}
	for _, key := range keys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		reserved[key] = true
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
	}
	return path, reserved, nil
}

func vapiApplyAliases(input map[string]any, aliases map[string]string) map[string]any {
	if len(aliases) == 0 {
		return input
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	for source, target := range aliases {
		if _, exists := out[target]; exists {
			continue
		}
		if value, ok := out[source]; ok {
			out[target] = value
			delete(out, source)
		}
	}
	return out
}

func vapiValidateOpenAIChat(input map[string]any) error {
	if input["stream"] == true {
		return contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by the connector.")
	}
	if input["squad"] != nil && input["squadId"] != nil {
		return contract.Errorf(contract.ErrInvalidInput, "squad and squadId cannot be used together.")
	}
	if input["assistant"] != nil && input["assistantId"] != nil {
		return contract.Errorf(contract.ErrInvalidInput, "assistant and assistantId cannot be used together.")
	}
	if input["sessionId"] != nil && input["previousChatId"] != nil {
		return contract.Errorf(contract.ErrInvalidInput, "sessionId and previousChatId cannot be used together.")
	}
	return nil
}

func vapiUploadBody(input map[string]any) (*providers.MultipartBody, error) {
	file, ok := input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file is required.")
	}
	name := providers.ProviderOptionalString(file, "name")
	if name == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.name is required.")
	}
	content := providers.ProviderOptionalString(file, "contentBase64")
	if content == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 is required.")
	}
	bytes, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 must be valid base64.")
	}
	mimeType := providers.ProviderOptionalString(file, "mimetype")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	parts := []providers.MultipartPart{{
		Name: "file", FileName: name, ContentType: mimeType, Content: bytes,
	}}
	for key, value := range input {
		if key == "file" || value == nil {
			continue
		}
		parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(vapiStringify(value))})
	}
	return &providers.MultipartBody{Parts: parts}, nil
}

func vapiStringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case int, float64, bool:
		return providers.ProviderStringValue(typed)
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func vapiAddQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			vapiAddQuery(query, key, item)
		}
	case map[string]any:
		if raw, err := json.Marshal(typed); err == nil {
			query.Add(key, string(raw))
		}
	default:
		query.Add(key, providers.ProviderStringValue(value))
	}
}

func vapiNormalizeResponse(payload any, shape string) any {
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	kind, rest, _ := strings.Cut(shape, ":")
	switch kind {
	case "single":
		key, snake := rest, vapiSnakeCase(rest)
		if data, ok := record["data"].(map[string]any); ok {
			if value, ok := data[key]; ok {
				return map[string]any{key: value}
			}
			if value, ok := data[snake]; ok {
				return map[string]any{key: value}
			}
		}
		if value, ok := record[key]; ok {
			return map[string]any{key: value}
		}
		if value, ok := record[snake]; ok {
			return map[string]any{key: value}
		}
		return map[string]any{key: payload}
	case "array", "paginated":
		parts := strings.Split(rest, ",")
		key, candidates := parts[0], parts[1:]
		items := vapiArrayPayload(payload, candidates)
		out := map[string]any{key: items}
		if kind == "paginated" {
			metadata := map[string]any{}
			if nested, ok := record["metadata"].(map[string]any); ok {
				for k, v := range nested {
					metadata[k] = v
				}
			}
			for _, field := range []string{"page", "limit", "total"} {
				if number, ok := providers.ProviderInteger(record[field]); ok {
					metadata[field] = number
				}
			}
			out["metadata"] = metadata
		}
		return out
	case "analytics":
		return map[string]any{"results": vapiArrayPayload(payload, []string{"results"})}
	case "details":
		if details, ok := record["details"].(map[string]any); ok {
			return map[string]any{"details": details}
		}
		return map[string]any{"details": record}
	case "tool_test":
		out := map[string]any{}
		for _, key := range []string{"success", "result", "error", "logs", "executionTimeMs", "execution_time_ms"} {
			if value, ok := record[key]; ok && value != nil {
				out[key] = value
			}
		}
		return out
	}
	return payload
}

func vapiArrayPayload(payload any, candidates []string) []any {
	if array, ok := payload.([]any); ok {
		return array
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	containers := []map[string]any{record}
	if data, ok := record["data"].(map[string]any); ok {
		containers = append(containers, data)
	}
	for _, container := range containers {
		for _, candidate := range candidates {
			if array, ok := container[candidate].([]any); ok {
				return array
			}
			if array, ok := container[vapiSnakeCase(candidate)].([]any); ok {
				return array
			}
		}
	}
	return []any{}
}

func vapiSnakeCase(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			b.WriteByte(byte(r + 32))
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimPrefix(b.String(), "_")
}
