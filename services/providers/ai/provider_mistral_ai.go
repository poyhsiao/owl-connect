package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mistralAPIBaseURL = "https://api.mistral.ai"

type mistralAiRoute struct {
	method       string
	path         string
	pathKeys     []string
	queryKeys    []string
	bodyOnDelete bool
	multipart    bool
	download     bool
}

var mistralAiRoutes = map[string]mistralAiRoute{
	"mistral_ai.list_models":                     {http.MethodGet, "/v1/models", nil, nil, false, false, false},
	"mistral_ai.get_model":                       {http.MethodGet, "/v1/models/{model_id}", []string{"model_id"}, nil, false, false, false},
	"mistral_ai.list_conversations":              {http.MethodGet, "/v1/conversations", nil, nil, false, false, false},
	"mistral_ai.start_conversation":              {http.MethodPost, "/v1/conversations", nil, nil, false, false, false},
	"mistral_ai.get_conversation":                {http.MethodGet, "/v1/conversations/{conversation_id}", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.delete_conversation":             {http.MethodDelete, "/v1/conversations/{conversation_id}", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.append_to_conversation":          {http.MethodPost, "/v1/conversations/{conversation_id}", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.get_conversation_history":        {http.MethodGet, "/v1/conversations/{conversation_id}/history", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.get_conversation_messages":       {http.MethodGet, "/v1/conversations/{conversation_id}/messages", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.restart_conversation":            {http.MethodPost, "/v1/conversations/{conversation_id}/restart", []string{"conversation_id"}, nil, false, false, false},
	"mistral_ai.list_agents":                     {http.MethodGet, "/v1/agents", nil, nil, false, false, false},
	"mistral_ai.create_agent":                    {http.MethodPost, "/v1/agents", nil, nil, false, false, false},
	"mistral_ai.get_agent":                       {http.MethodGet, "/v1/agents/{agent_id}", []string{"agent_id"}, nil, false, false, false},
	"mistral_ai.update_agent":                    {http.MethodPatch, "/v1/agents/{agent_id}", []string{"agent_id"}, nil, false, false, false},
	"mistral_ai.delete_agent":                    {http.MethodDelete, "/v1/agents/{agent_id}", []string{"agent_id"}, nil, false, false, false},
	"mistral_ai.update_agent_version":            {http.MethodPatch, "/v1/agents/{agent_id}/version", []string{"agent_id"}, []string{"version"}, false, false, false},
	"mistral_ai.list_agent_versions":             {http.MethodGet, "/v1/agents/{agent_id}/versions", []string{"agent_id"}, nil, false, false, false},
	"mistral_ai.get_agent_version":               {http.MethodGet, "/v1/agents/{agent_id}/versions/{version}", []string{"agent_id", "version"}, nil, false, false, false},
	"mistral_ai.create_or_update_agent_alias":    {http.MethodPut, "/v1/agents/{agent_id}/aliases", []string{"agent_id"}, []string{"alias", "version"}, false, false, false},
	"mistral_ai.list_agent_aliases":              {http.MethodGet, "/v1/agents/{agent_id}/aliases", []string{"agent_id"}, nil, false, false, false},
	"mistral_ai.create_chat_completion":          {http.MethodPost, "/v1/chat/completions", nil, nil, false, false, false},
	"mistral_ai.create_fim_completion":           {http.MethodPost, "/v1/fim/completions", nil, nil, false, false, false},
	"mistral_ai.create_agents_completion":        {http.MethodPost, "/v1/agents/completions", nil, nil, false, false, false},
	"mistral_ai.create_embeddings":               {http.MethodPost, "/v1/embeddings", nil, nil, false, false, false},
	"mistral_ai.create_moderation":               {http.MethodPost, "/v1/moderations", nil, nil, false, false, false},
	"mistral_ai.create_chat_moderation":          {http.MethodPost, "/v1/chat/moderations", nil, nil, false, false, false},
	"mistral_ai.create_ocr":                      {http.MethodPost, "/v1/ocr", nil, nil, false, false, false},
	"mistral_ai.create_audio_transcription":      {http.MethodPost, "/v1/audio/transcriptions", nil, nil, false, true, false},
	"mistral_ai.list_files":                      {http.MethodGet, "/v1/files", nil, nil, false, false, false},
	"mistral_ai.upload_file":                     {http.MethodPost, "/v1/files", nil, nil, false, true, false},
	"mistral_ai.retrieve_file":                   {http.MethodGet, "/v1/files/{file_id}", []string{"file_id"}, nil, false, false, false},
	"mistral_ai.delete_file":                     {http.MethodDelete, "/v1/files/{file_id}", []string{"file_id"}, nil, false, false, false},
	"mistral_ai.download_file":                   {http.MethodGet, "/v1/files/{file_id}/content", []string{"file_id"}, nil, false, false, true},
	"mistral_ai.get_file_signed_url":             {http.MethodGet, "/v1/files/{file_id}/url", []string{"file_id"}, nil, false, false, false},
	"mistral_ai.get_fine_tuning_jobs":            {http.MethodGet, "/v1/fine_tuning/jobs", nil, nil, false, false, false},
	"mistral_ai.list_batch_jobs":                 {http.MethodGet, "/v1/batch/jobs", nil, nil, false, false, false},
	"mistral_ai.list_libraries":                  {http.MethodGet, "/v1/libraries", nil, nil, false, false, false},
	"mistral_ai.create_library":                  {http.MethodPost, "/v1/libraries", nil, nil, false, false, false},
	"mistral_ai.get_library":                     {http.MethodGet, "/v1/libraries/{library_id}", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.update_library":                  {http.MethodPut, "/v1/libraries/{library_id}", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.delete_library":                  {http.MethodDelete, "/v1/libraries/{library_id}", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.list_library_documents":          {http.MethodGet, "/v1/libraries/{library_id}/documents", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.upload_library_document":         {http.MethodPost, "/v1/libraries/{library_id}/documents", []string{"library_id"}, nil, false, true, false},
	"mistral_ai.get_library_document":            {http.MethodGet, "/v1/libraries/{library_id}/documents/{document_id}", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.update_library_document":         {http.MethodPut, "/v1/libraries/{library_id}/documents/{document_id}", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.delete_library_document":         {http.MethodDelete, "/v1/libraries/{library_id}/documents/{document_id}", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.get_document_text_content":       {http.MethodGet, "/v1/libraries/{library_id}/documents/{document_id}/text_content", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.get_document_status":             {http.MethodGet, "/v1/libraries/{library_id}/documents/{document_id}/status", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.get_document_signed_url":         {http.MethodGet, "/v1/libraries/{library_id}/documents/{document_id}/signed-url", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.get_document_extracted_text_url": {http.MethodGet, "/v1/libraries/{library_id}/documents/{document_id}/extracted-text-signed-url", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.reprocess_document":              {http.MethodPost, "/v1/libraries/{library_id}/documents/{document_id}/reprocess", []string{"library_id", "document_id"}, nil, false, false, false},
	"mistral_ai.list_library_shares":             {http.MethodGet, "/v1/libraries/{library_id}/share", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.create_library_share":            {http.MethodPut, "/v1/libraries/{library_id}/share", []string{"library_id"}, nil, false, false, false},
	"mistral_ai.delete_library_share":            {http.MethodDelete, "/v1/libraries/{library_id}/share", []string{"library_id"}, nil, true, false, false},
}

type mistralAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMistralAiExecutor() *mistralAiExecutor {
	return &mistralAiExecutor{client: http.DefaultClient, baseURL: mistralAPIBaseURL}
}

func (e *mistralAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mistral AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := mistralAiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if stream, ok := req.Input["stream"].(bool); ok && stream {
		return nil, contract.Errorf(contract.ErrInvalidInput, "streaming is not supported.")
	}

	path, query, remaining, err := mistralAiBuildURL(route, req.Input)
	if err != nil {
		return nil, err
	}
	if route.download {
		return e.downloadFile(ctx, auth.HeaderValue, secret, providers.ProviderStringValue(req.Input["file_id"]))
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     e.baseURL + path + query,
		Headers: headers,
	}
	switch {
	case route.multipart:
		parts, err := mistralAiMultipartParts(remaining, req.ActionID)
		if err != nil {
			return nil, err
		}
		call.Multipart = &providers.MultipartBody{Parts: parts}
	case route.method == http.MethodPost || route.method == http.MethodPut || route.method == http.MethodPatch ||
		(route.method == http.MethodDelete && route.bodyOnDelete):
		call.Body = remaining
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := mistralAiErrorMessage(payload)
		if message == "" {
			message = mistralAiStatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if status == http.StatusNoContent {
		return map[string]any{"deleted": true}, nil
	}
	return payload, nil
}

func (e *mistralAiExecutor) downloadFile(ctx context.Context, headerValue, secret, fileID string) (any, error) {
	if fileID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file_id is required.")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + "/v1/files/" + providers.JSEncode(fileID) + "/content",
		Headers: map[string]string{"Authorization": headerValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, string(raw)), secret)
	}
	return map[string]any{
		"contentBase64": base64.StdEncoding.EncodeToString(raw),
		"sizeBytes":     len(raw),
	}, nil
}

func mistralAiBuildURL(route mistralAiRoute, input map[string]any) (string, string, map[string]any, error) {
	remaining := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			remaining[key] = value
		}
	}
	path := route.path
	for _, key := range route.pathKeys {
		value := providers.ProviderStringValue(remaining[key])
		if value == "" {
			return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		path = strings.Replace(path, "{"+key+"}", providers.JSEncode(value), 1)
		delete(remaining, key)
	}

	q := url.Values{}
	if route.method == http.MethodGet || (route.method == http.MethodDelete && !route.bodyOnDelete) {
		for key, value := range remaining {
			mistralAiAppendQuery(q, key, value)
		}
		remaining = map[string]any{}
	} else {
		for _, key := range route.queryKeys {
			if value, exists := remaining[key]; exists {
				mistralAiAppendQuery(q, key, value)
				delete(remaining, key)
			}
		}
	}
	query := ""
	if len(q) > 0 {
		query = "?" + q.Encode()
	}
	return path, query, remaining, nil
}

func mistralAiAppendQuery(q url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case []any:
		for _, item := range typed {
			mistralAiAppendQuery(q, key, item)
		}
	case map[string]any:
		raw, err := json.Marshal(typed)
		if err == nil {
			q.Add(key, string(raw))
		}
	default:
		q.Add(key, providers.ProviderStringValue(value))
	}
}

func mistralAiMultipartParts(input map[string]any, action string) ([]providers.MultipartPart, error) {
	parts := []providers.MultipartPart{}
	for key, value := range input {
		if key == "file" {
			continue
		}
		if action == "mistral_ai.create_audio_transcription" && (key == "file_id" || key == "file_url") {
			parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringValue(value))})
			continue
		}
		switch typed := value.(type) {
		case map[string]any:
			raw, err := json.Marshal(typed)
			if err != nil {
				return nil, err
			}
			parts = append(parts, providers.MultipartPart{Name: key, Content: raw})
		case []any:
			for _, item := range typed {
				parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringValue(item))})
			}
		default:
			parts = append(parts, providers.MultipartPart{Name: key, Content: []byte(providers.ProviderStringValue(value))})
		}
	}
	if file, ok := input["file"].(map[string]any); ok {
		content := providers.ProviderStringValue(file["content_base64"])
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.content_base64 must be valid base64.")
		}
		parts = append(parts, providers.MultipartPart{
			Name:        "file",
			FileName:    providers.ProviderOptionalString(file, "filename"),
			ContentType: providers.ProviderOptionalString(file, "content_type"),
			Content:     decoded,
		})
	}
	return parts, nil
}

func mistralAiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "detail", "error"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			return value
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		return providers.ProviderOptionalString(nested, "message")
	}
	return ""
}

// mistralAiStatusText keeps status code context available for callers inspecting errors.
func mistralAiStatusText(status int) string {
	return "Mistral AI request failed with status " + strconv.Itoa(status)
}
