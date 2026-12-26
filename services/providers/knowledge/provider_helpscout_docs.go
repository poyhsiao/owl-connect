package knowledge

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const helpscoutDocsAPIBaseURL = "https://docsapi.helpscout.net/v1"

type helpscoutDocsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHelpscoutDocsExecutor() *helpscoutDocsExecutor {
	return &helpscoutDocsExecutor{client: http.DefaultClient, baseURL: helpscoutDocsAPIBaseURL}
}

func (e *helpscoutDocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Help Scout Docs", providers.APIKeyBasic(":X"))
	if err != nil {
		return nil, err
	}

	path, envelopeKey := "", ""
	query := url.Values{}
	switch req.ActionID {
	case "helpscout_docs.list_sites":
		path, envelopeKey = "sites", "sites"
	case "helpscout_docs.list_collections":
		path, envelopeKey = "collections", "collections"
	case "helpscout_docs.list_categories":
		collectionID, err := providers.ProviderInputString(req.Input, "collectionId")
		if err != nil {
			return nil, err
		}
		path, envelopeKey = "collections/"+providers.JSEncode(collectionID)+"/categories", "categories"
	case "helpscout_docs.list_articles":
		collectionID := providers.ProviderOptionalString(req.Input, "collectionId")
		categoryID := providers.ProviderOptionalString(req.Input, "categoryId")
		if (collectionID != "" && categoryID != "") || (collectionID == "" && categoryID == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of collectionId or categoryId.")
		}
		if collectionID != "" {
			path = "collections/" + providers.JSEncode(collectionID) + "/articles"
		} else {
			path = "categories/" + providers.JSEncode(categoryID) + "/articles"
		}
		envelopeKey = "articles"
	case "helpscout_docs.search_articles":
		path, envelopeKey = "search/articles", "articles"
		searchTerm, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		query.Set("query", searchTerm)
		for _, key := range []string{"collectionId", "siteId", "visibility"} {
			if text := providers.ProviderOptionalString(req.Input, key); text != "" {
				query.Set(key, text)
			}
		}
	case "helpscout_docs.get_article":
		id, err := providers.ProviderInputString(req.Input, "articleIdOrNumber")
		if err != nil {
			return nil, err
		}
		path = "articles/" + providers.JSEncode(id)
		if draft, ok := req.Input["draft"].(bool); ok {
			query.Set("draft", fmt.Sprint(draft))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if envelopeKey != "" {
		if page := helpscoutDocsNumber(req.Input["page"]); page != "" {
			query.Set("page", page)
		}
		if pageSize := helpscoutDocsNumber(req.Input["pageSize"]); pageSize != "" {
			query.Set("pageSize", pageSize)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{
			"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":X")),
			"accept":        "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(helpscoutDocsErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Help Scout Docs response must be an object.")
	}

	if envelopeKey == "" {
		article, ok := record["article"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Help Scout Docs article response is missing article.")
		}
		return map[string]any{"article": article}, nil
	}
	container, ok := record[envelopeKey].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Help Scout Docs response is missing %s.", envelopeKey)
	}
	items, _ := container["items"].([]any)
	if items == nil {
		items = []any{}
	}
	return map[string]any{
		"page":  helpscoutDocsIntOrNil(container["page"]),
		"pages": helpscoutDocsIntOrNil(container["pages"]),
		"count": helpscoutDocsIntOrNil(container["count"]),
		"items": items,
	}, nil
}

func helpscoutDocsNumber(value any) string {
	switch typed := value.(type) {
	case int:
		return fmt.Sprint(typed)
	case float64:
		return fmt.Sprint(int64(typed))
	default:
		return ""
	}
}

func helpscoutDocsIntOrNil(value any) any {
	if n, ok := value.(float64); ok && n == float64(int64(n)) {
		return n
	}
	if n, ok := value.(int); ok {
		return float64(n)
	}

	return nil
}

func helpscoutDocsErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "Message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return fmt.Sprintf("Help Scout Docs request failed with status %d", status)
}
