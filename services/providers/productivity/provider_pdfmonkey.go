package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pdfmonkeyBaseURL = "https://api.pdfmonkey.io"

type pdfmonkeyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPdfmonkeyExecutor() *pdfmonkeyExecutor {
	return &pdfmonkeyExecutor{client: http.DefaultClient, baseURL: pdfmonkeyBaseURL}
}

type pdfmonkeyRoute struct {
	method       string
	path         string
	pathKey      string
	query        []string
	queryAliases map[string]string
	required     []string
	body         bool
}

var pdfmonkeyRoutes = map[string]pdfmonkeyRoute{
	"pdfmonkey.get_current_user": {path: "/api/v1/current_user"},
	"pdfmonkey.create_document": {
		method: http.MethodPost, path: "/api/v1/documents", body: true,
		required: []string{"documentTemplateId"},
	},
	"pdfmonkey.get_document":      {path: "/api/v1/documents/", pathKey: "documentId", required: []string{"documentId"}},
	"pdfmonkey.get_document_card": {path: "/api/v1/document_cards/", pathKey: "documentId", required: []string{"documentId"}},
	"pdfmonkey.list_document_cards": {
		path:  "/api/v1/document_cards",
		query: []string{"page[number]", "q[document_template_id]", "q[status]", "q[workspace_id]", "q[updated_since]", "q[search]"},
		queryAliases: map[string]string{
			"page[number]": "pageNumber", "q[document_template_id]": "documentTemplateId",
			"q[status]": "status", "q[workspace_id]": "workspaceId", "q[updated_since]": "updatedSince", "q[search]": "search",
		},
	},
	"pdfmonkey.list_document_template_cards": {
		path: "/api/v1/document_template_cards", required: []string{"workspaceId"},
		query:        []string{"q[workspace_id]", "q[folders]", "page", "sort"},
		queryAliases: map[string]string{"q[workspace_id]": "workspaceId", "q[folders]": "folders", "page": "page", "sort": "sort"},
	},
	"pdfmonkey.get_document_template": {
		path: "/api/v1/document_templates/", pathKey: "templateId", required: []string{"templateId"},
	},
}

func (e *pdfmonkeyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := pdfmonkeyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PDFMonkey", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, _ := providers.ProviderInputString(input, route.pathKey)
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		inputKey := key
		if alias, ok := route.queryAliases[key]; ok {
			inputKey = alias
		}
		value, present := input[inputKey]
		if !present || value == nil {
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		document := map[string]any{"document_template_id": strings.TrimSpace(input["documentTemplateId"].(string))}
		for key, targetKey := range map[string]string{"payload": "payload", "meta": "meta", "status": "status"} {
			value := input[key]
			if text, ok := value.(string); ok {
				value = strings.TrimSpace(text)
			}
			if value == nil || value == "" {
				continue
			}
			if key == "payload" || key == "meta" {
				if _, isString := value.(string); !isString {
					if _, isObject := value.(map[string]any); !isObject {
						return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a JSON object or string.", key)
					}
				}
			}
			document[targetKey] = value
		}
		call.Body = map[string]any{"document": document}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pdfmonkeyErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PDFMonkey returned an invalid response object.")
	}
	switch req.ActionID {
	case "pdfmonkey.get_current_user":
		return map[string]any{"currentUser": record["current_user"]}, nil
	case "pdfmonkey.create_document", "pdfmonkey.get_document":
		return map[string]any{"document": record["document"]}, nil
	case "pdfmonkey.get_document_card":
		return map[string]any{"documentCard": record["document_card"]}, nil
	case "pdfmonkey.get_document_template":
		return map[string]any{"documentTemplate": record["document_template"]}, nil
	case "pdfmonkey.list_document_cards":
		return map[string]any{"documentCards": record["document_cards"], "pagination": pdfmonkeyPagination(record)}, nil
	default:
		return map[string]any{"documentTemplateCards": record["document_template_cards"], "pagination": pdfmonkeyPagination(record)}, nil
	}
}

func pdfmonkeyPagination(record map[string]any) any {
	meta, _ := record["meta"].(map[string]any)
	if meta == nil {
		return nil
	}
	return map[string]any{
		"currentPage": meta["current_page"],
		"nextPage":    providers.ProviderNullableNumber(meta["next_page"]),
		"prevPage":    providers.ProviderNullableNumber(meta["prev_page"]),
		"totalPages":  meta["total_pages"],
	}
}

func pdfmonkeyErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	if record, ok := payload.(map[string]any); ok {
		if list, ok := record["errors"].([]any); ok {
			for _, item := range list {
				if message := providers.ProviderErrorMessage(item); message != "" {
					return message
				}
			}
		}
	}
	return "pdfmonkey request failed with HTTP " + strconv.Itoa(status) + "."
}
