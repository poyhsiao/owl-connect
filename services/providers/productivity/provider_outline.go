package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const outlineDefaultBaseURL = "https://app.getoutline.com/api"

type outlineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOutlineExecutor() *outlineExecutor {
	return &outlineExecutor{client: http.DefaultClient, baseURL: outlineDefaultBaseURL}
}

type outlineRoute struct {
	path     string
	bodyKeys []string
	required []string
	listKey  string
	single   string
}

var outlineRoutes = map[string]outlineRoute{
	"outline.list_collections": {
		path: "/collections.list", listKey: "collections",
		bodyKeys: []string{"offset", "limit", "sort", "direction", "query", "statusFilter"},
	},
	"outline.get_collection": {
		path: "/collections.info", single: "collection", required: []string{"id"}, bodyKeys: []string{"id"},
	},
	"outline.list_collection_documents": {
		path: "/collections.documents", listKey: "tree", required: []string{"id"}, bodyKeys: []string{"id"},
	},
	"outline.list_documents": {
		path: "/documents.list", listKey: "documents",
		bodyKeys: []string{"offset", "limit", "sort", "direction", "collectionId", "userId", "backlinkDocumentId", "parentDocumentId", "statusFilter"},
	},
	"outline.search_documents": {
		path: "/documents.search", listKey: "documents", required: []string{"query"},
		bodyKeys: []string{"query", "offset", "limit", "userId", "collectionId", "documentId", "statusFilter", "dateFilter", "shareId", "snippetMinWords", "snippetMaxWords", "sort", "direction"},
	},
	"outline.get_document": {
		path: "/documents.info", single: "document",
		bodyKeys: []string{"id", "shareId"},
	},
}

func (e *outlineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := outlineRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey   string         `json:"apiKey"`
		BaseURL  string         `json:"baseUrl"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Outline Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	baseURL, err := outlineBaseURL(credential.BaseURL, credential.Metadata, e.baseURL)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "outline.get_document" && providers.ProviderOptionalString(input, "id") == "" && providers.ProviderOptionalString(input, "shareId") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of id or shareId.")
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	body := map[string]any{}
	for _, key := range route.bodyKeys {
		if value, present := input[key]; present && value != nil {
			body[key] = value
		}
	}
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     baseURL + route.path,
		Headers: map[string]string{"Authorization": "Bearer " + secret, "content-type": "application/json", "accept": "application/json"},
		Body:    body,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(outlineStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Outline returned an invalid JSON payload."), secret)
	}
	data, exists := record["data"]
	if !exists {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Outline response did not include data."), secret)
	}
	result := map[string]any{}
	if route.listKey != "" {
		items, ok := data.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Outline returned an invalid list payload."), secret)
		}
		result[route.listKey] = items
		result["pagination"] = outlinePagination(record["pagination"])
		return result, nil
	}
	if route.single != "" {
		object, ok := data.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Outline %s was missing from the response.", route.single), secret)
		}
		result[route.single] = object
	}
	return result, nil
}

func outlineBaseURL(baseURL string, metadata map[string]any, defaultURL string) (string, error) {
	candidate := baseURL
	if candidate == "" {
		if raw, ok := metadata["baseUrl"].(string); ok {
			candidate = raw
		}
	}
	if candidate == "" {
		candidate = defaultURL
	}
	allowPrivate := providers.AllowPrivateNetwork()
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		(parsed.Scheme != "https" && !(allowPrivate && parsed.Scheme == "http")) {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Outline Connection baseUrl must be an HTTPS URL.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "The Outline Connection baseUrl must target a public host.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api") {
		path += "/api"
	}

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func outlinePagination(value any) map[string]any {
	record, _ := value.(map[string]any)
	offset, _ := providers.ProviderInteger(record["offset"])
	limit, _ := providers.ProviderInteger(record["limit"])

	return map[string]any{"offset": offset, "limit": limit}
}

func outlineStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
