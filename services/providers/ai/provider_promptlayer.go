package ai

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const promptlayerAPIBaseURL = "https://api.promptlayer.com"

type promptlayerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPromptlayerExecutor() *promptlayerExecutor {
	return &promptlayerExecutor{client: http.DefaultClient, baseURL: promptlayerAPIBaseURL}
}

var promptlayerActionNames = map[string]bool{
	"promptlayer.get_request":            true,
	"promptlayer.list_prompt_templates":  true,
	"promptlayer.get_prompt_template":    true,
	"promptlayer.list_tables":            true,
	"promptlayer.list_table_sheets":      true,
	"promptlayer.list_table_sheet_rows":  true,
}

func (e *promptlayerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !promptlayerActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PromptLayer", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "promptlayer.get_request":
		id, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		path = "/api/public/v2/requests/" + providers.JSEncode(id)
	case "promptlayer.list_prompt_templates":
		path = "/prompt-templates"
		if err := promptlayerQueryFields(query, req.Input, []promptlayerField{
			{"page", "page", "int"}, {"perPage", "per_page", "int"},
			{"label", "label", "string"}, {"name", "name", "string"},
			{"status", "status", "string"}, {"externalSource", "external_source", "string"},
			{"externalId", "external_id", "string"}, {"createdByEmail", "created_by_email", "string"},
			{"createdAfter", "created_after", "string"}, {"createdBefore", "created_before", "string"},
			{"updatedAfter", "updated_after", "string"}, {"updatedBefore", "updated_before", "string"},
			{"sortBy", "sort_by", "string"}, {"sortOrder", "sort_order", "string"},
			{"isSnippet", "is_snippet", "bool"},
		}); err != nil {
			return nil, err
		}
		if req.Input["tags"] != nil {
			tags, err := providers.ProviderInputStrings(req.Input, "tags")
			if err != nil {
				return nil, err
			}
			for _, tag := range tags {
				query.Add("tags", tag)
			}
		}
	case "promptlayer.get_prompt_template":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/prompt-templates/"+providers.JSEncode(identifier)
		body = map[string]any{}
		for inputKey, requestKey := range map[string]string{
			"version": "version", "workspaceId": "workspace_id", "label": "label", "provider": "provider",
			"inputVariables": "input_variables", "metadataFilters": "metadata_filters", "model": "model",
			"modelParameterOverrides": "model_parameter_overrides",
		} {
			if req.Input[inputKey] != nil {
				body[requestKey] = req.Input[inputKey]
			}
		}
	case "promptlayer.list_tables":
		path = "/api/public/v2/tables"
		if err := promptlayerQueryFields(query, req.Input, []promptlayerField{
			{"folderId", "folder_id", "int"}, {"name", "name", "string"}, {"cursor", "cursor", "string"},
			{"limit", "limit", "int"}, {"order", "order", "string"}, {"promptId", "prompt_id", "int"},
			{"promptVersionId", "prompt_version_id", "int"}, {"promptLabelId", "prompt_label_id", "int"},
		}); err != nil {
			return nil, err
		}
	case "promptlayer.list_table_sheets":
		tableID, err := providers.ProviderInputString(req.Input, "tableId")
		if err != nil {
			return nil, err
		}
		path = "/api/public/v2/tables/" + providers.JSEncode(tableID) + "/sheets"
		if err := promptlayerQueryFields(query, req.Input, []promptlayerField{
			{"cursor", "cursor", "string"}, {"limit", "limit", "int"}, {"order", "order", "string"},
			{"promptId", "prompt_id", "int"}, {"promptVersionId", "prompt_version_id", "int"},
			{"promptLabelId", "prompt_label_id", "int"},
		}); err != nil {
			return nil, err
		}
	case "promptlayer.list_table_sheet_rows":
		tableID, err := providers.ProviderInputString(req.Input, "tableId")
		if err != nil {
			return nil, err
		}
		sheetID, err := providers.ProviderInputString(req.Input, "sheetId")
		if err != nil {
			return nil, err
		}
		path = "/api/public/v2/tables/" + providers.JSEncode(tableID) + "/sheets/" + providers.JSEncode(sheetID) + "/rows"
		if err := promptlayerQueryFields(query, req.Input, []promptlayerField{
			{"includeSystemColumns", "include_system_columns", "bool"},
			{"includeExecutionMetadataAggregates", "include_execution_metadata_aggregates", "bool"},
			{"cursor", "cursor", "string"}, {"limit", "limit", "int"}, {"order", "order", "string"},
			{"includeColumns", "include_columns", "bool"}, {"includeRowCount", "include_row_count", "bool"},
		}); err != nil {
			return nil, err
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "X-API-KEY": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	return payload, nil
}

type promptlayerField struct {
	input string
	query string
	kind  string
}

func promptlayerQueryFields(query url.Values, input map[string]any, fields []promptlayerField) error {
	for _, field := range fields {
		switch field.kind {
		case "int":
			value, ok, err := providers.ProviderOptionalInt(input, field.input)
			if err != nil {
				return err
			}
			if ok {
				query.Set(field.query, strconv.Itoa(value))
			}
		case "bool":
			value, ok, err := providers.ProviderOptionalBool(input, field.input)
			if err != nil {
				return err
			}
			if ok {
				query.Set(field.query, strconv.FormatBool(value))
			}
		default:
			if value := providers.ProviderOptionalString(input, field.input); value != "" {
				query.Set(field.query, value)
			}
		}
	}
	return nil
}
