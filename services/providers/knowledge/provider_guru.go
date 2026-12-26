package knowledge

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

const guruAPIBaseURL = "https://api.getguru.com"

type guruCredential struct {
	Username string `json:"username"`
}

type guruExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGuruExecutor() *guruExecutor {
	return &guruExecutor{client: http.DefaultClient, baseURL: guruAPIBaseURL}
}

func (e *guruExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Guru")
	if err != nil {
		return nil, err
	}
	var credential guruCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Guru Connection credential must be JSON with an apiKey.")
	}
	// Guru authenticates with Basic "<username>:<apiKey>".
	auth := providers.APIKeyAuth{HeaderName: "Authorization", HeaderValue: guruBasicAuth(credential.Username, secret)}
	if strings.TrimSpace(credential.Username) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Guru Connection credential needs a username.")
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "guru.get_current_identity":
		path = "/api/v1/whoami"
	case "guru.search_cards":
		path = "/api/v1/search/query"
		for _, key := range []string{
			"q", "searchTerms", "queryType", "showArchived", "maxResults",
			"sortField", "sortOrder", "includeCardAttributes", "token",
		} {
			guruSetQuery(query, key, req.Input[key])
		}
	case "guru.get_card":
		id, err := providers.ProviderInputString(req.Input, "cardId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/cards/" + providers.JSEncode(id) + "/extended"
	case "guru.list_collections":
		path = "/api/v1/collections"
		for _, key := range []string{"search", "sortField", "sortDir", "filter"} {
			guruSetQuery(query, key, req.Input[key])
		}
	case "guru.get_team_stats":
		id, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/teams/" + providers.JSEncode(id) + "/stats"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers:        map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, guruStatusError(status, providers.ProviderRedactKey(guruErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	switch req.ActionID {
	case "guru.get_current_identity":
		return map[string]any{"identity": payload}, nil
	case "guru.search_cards":
		return map[string]any{"cards": payload, "links": guruParseLinks(responseHeaders.Get("Link"))}, nil
	case "guru.get_card":
		return map[string]any{"card": payload}, nil
	case "guru.list_collections":
		return map[string]any{"collections": payload}, nil
	case "guru.get_team_stats":
		return map[string]any{"teamStats": payload}, nil
	default:
		return payload, nil
	}
}

func guruBasicAuth(username, apiKey string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+apiKey))
}

func guruSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case int:
		query.Set(key, fmt.Sprint(typed))
	case float64:
		query.Set(key, fmt.Sprint(int64(typed)))
	case bool:
		query.Set(key, fmt.Sprint(typed))
	}
}

func guruParseLinks(header string) map[string]any {
	links := map[string]any{}
	for _, part := range strings.Split(header, ",") {
		trimmed := strings.TrimSpace(part)
		start, end := strings.Index(trimmed, "<"), strings.Index(trimmed, ">")
		if start != 0 || end <= start {
			continue
		}
		link := trimmed[start+1 : end]
		switch {
		case strings.Contains(trimmed, `rel="next"`):
			links["next"] = link
			if token := guruTokenFromURL(link); token != "" {
				links["nextToken"] = token
			}
		case strings.Contains(trimmed, `rel="prev"`), strings.Contains(trimmed, `rel="previous"`):
			links["previous"] = link
			if token := guruTokenFromURL(link); token != "" {
				links["previousToken"] = token
			}
		}
	}
	if len(links) == 0 {
		return nil
	}

	return links
}

func guruTokenFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	return parsed.Query().Get("token")
}

func guruStatusError(status int, message string) error {
	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func guruErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Guru request failed with status %d", status)
}
