package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	docsbotAIAdminBase = "https://docsbot.ai/api"
	docsbotAIAPIBase   = "https://api.docsbot.ai"
)

// DocsbotAIExecutor implements the DocsBot AI team, bot and search actions.
type DocsbotAIExecutor struct {
	Client       *http.Client
	AdminBaseURL string
	APIBaseURL   string
}

func NewDocsbotAIExecutor() *DocsbotAIExecutor { return &DocsbotAIExecutor{} }

func (e *DocsbotAIExecutor) adminBase() string {
	if e.AdminBaseURL != "" {
		return e.AdminBaseURL
	}

	return docsbotAIAdminBase
}

func (e *DocsbotAIExecutor) apiBase() string {
	if e.APIBaseURL != "" {
		return e.APIBaseURL
	}

	return docsbotAIAPIBase
}

func (e *DocsbotAIExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DocsbotAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "docsbot_ai.list_teams", "docsbot_ai.get_team", "docsbot_ai.list_bots",
		"docsbot_ai.get_bot", "docsbot_ai.semantic_search", "docsbot_ai.fetch_document":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DocsBot AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "docsbot_ai.list_teams":
		payload, err := e.request(ctx, auth, secret, e.adminBase()+"/teams", http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		items, err := docsbotAIArray(payload, "DocsBot AI returned an invalid teams payload")
		if err != nil {
			return nil, err
		}
		teams := make([]any, 0, len(items))
		for _, item := range items {
			team, err := docsbotAITeam(item)
			if err != nil {
				return nil, err
			}
			teams = append(teams, team)
		}

		return map[string]any{"teams": teams}, nil
	case "docsbot_ai.get_team":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, e.adminBase()+"/teams/"+url.PathEscape(teamID), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := docsbotAIObject(payload, "DocsBot team payload")
		if err != nil {
			return nil, err
		}
		team, err := docsbotAITeam(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"team": team}, nil
	case "docsbot_ai.list_bots":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, e.adminBase()+"/teams/"+url.PathEscape(teamID)+"/bots", http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		items, err := docsbotAIArray(payload, "DocsBot AI returned an invalid bots payload")
		if err != nil {
			return nil, err
		}
		bots := make([]any, 0, len(items))
		for _, item := range items {
			bot, err := docsbotAIBot(item)
			if err != nil {
				return nil, err
			}
			bots = append(bots, bot)
		}

		return map[string]any{"bots": bots}, nil
	case "docsbot_ai.get_bot":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		path := e.adminBase() + "/teams/" + url.PathEscape(teamID) + "/bots/" + url.PathEscape(botID)
		payload, err := e.request(ctx, auth, secret, path, http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := docsbotAIObject(payload, "DocsBot bot payload")
		if err != nil {
			return nil, err
		}
		bot, err := docsbotAIBot(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"bot": bot}, nil
	case "docsbot_ai.semantic_search":
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		body, err := docsbotAISearchBody(req.Input, query)
		if err != nil {
			return nil, err
		}
		path := e.apiBase() + "/teams/" + url.PathEscape(teamID) + "/bots/" + url.PathEscape(botID) + "/search"
		payload, err := e.request(ctx, auth, secret, path, http.MethodPost, body)
		if err != nil {
			return nil, err
		}
		items, err := docsbotAIArray(payload, "DocsBot AI returned an invalid search payload")
		if err != nil {
			return nil, err
		}
		results := make([]any, 0, len(items))
		for _, item := range items {
			source, err := docsbotAISource(item)
			if err != nil {
				return nil, err
			}
			results = append(results, source)
		}

		return map[string]any{"results": results}, nil
	default:
		teamID, err := providers.ProviderInputString(req.Input, "teamId")
		if err != nil {
			return nil, err
		}
		botID, err := providers.ProviderInputString(req.Input, "botId")
		if err != nil {
			return nil, err
		}
		fileID, err := providers.ProviderInputString(req.Input, "fileId")
		if err != nil {
			return nil, err
		}
		path := e.apiBase() + "/teams/" + url.PathEscape(teamID) + "/bots/" + url.PathEscape(botID) + "/fetch"
		payload, err := e.request(ctx, auth, secret, path, http.MethodPost, map[string]any{"file_id": fileID})
		if err != nil {
			return nil, err
		}
		record, err := docsbotAIObject(payload, "DocsBot fetch payload")
		if err != nil {
			return nil, err
		}
		source, err := docsbotAISource(record)
		if err != nil {
			return nil, err
		}

		return map[string]any{"document": source}, nil
	}
}

func (e *DocsbotAIExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, endpoint, method string, body any) (any, error) {
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := docsbotAIErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("DocsBot AI request failed (%d)", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func docsbotAIErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"error", "message", "detail"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func docsbotAIArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", label)
	}

	return items, nil
}

func docsbotAIObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object", label)
	}

	return record, nil
}

func docsbotAIRequiredString(record map[string]any, field string) (string, error) {
	text, ok := record[field].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "DocsBot AI response is missing %s", field)
	}

	return text, nil
}

func docsbotAITeam(payload any) (map[string]any, error) {
	record, err := docsbotAIObject(payload, "DocsBot team")
	if err != nil {
		return nil, err
	}
	id, err := docsbotAIRequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	name, err := docsbotAIRequiredString(record, "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "name": name,
		"createdAt": docsbotAIOptional(record, "createdAt"), "status": docsbotAIOptional(record, "status"),
		"botCount": docsbotAIOptional(record, "botCount"), "questionCount": docsbotAIOptional(record, "questionCount"),
		"pageCount": docsbotAIOptional(record, "pageCount"), "sourceCount": docsbotAIOptional(record, "sourceCount"),
		"chunkCount": docsbotAIOptional(record, "chunkCount"), "raw": record,
	}, nil
}

func docsbotAIBot(payload any) (map[string]any, error) {
	record, err := docsbotAIObject(payload, "DocsBot bot")
	if err != nil {
		return nil, err
	}
	id, err := docsbotAIRequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	name, err := docsbotAIRequiredString(record, "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "name": name,
		"description": docsbotAIOptional(record, "description"), "privacy": docsbotAIOptional(record, "privacy"),
		"status": docsbotAIOptional(record, "status"), "model": docsbotAIOptional(record, "model"),
		"createdAt":     docsbotAIOptional(record, "createdAt"),
		"questionCount": docsbotAIOptional(record, "questionCount"), "pageCount": docsbotAIOptional(record, "pageCount"),
		"sourceCount": docsbotAIOptional(record, "sourceCount"), "chunkCount": docsbotAIOptional(record, "chunkCount"),
		"raw": record,
	}, nil
}

func docsbotAISource(payload any) (map[string]any, error) {
	record, err := docsbotAIObject(payload, "DocsBot source")
	if err != nil {
		return nil, err
	}
	content, err := docsbotAIRequiredString(record, "content")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"title": docsbotAIOptional(record, "title"), "url": docsbotAIOptional(record, "url"),
		"fileId": docsbotAIOptional(record, "fileId"), "page": docsbotAIOptional(record, "page"),
		"content": content, "raw": record,
	}, nil
}

func docsbotAIOptional(record map[string]any, field string) any {
	if value, ok := record[field]; ok {
		return value
	}

	return nil
}

func docsbotAISearchBody(input map[string]any, query string) (map[string]any, error) {
	body := map[string]any{"query": query}
	if value, ok, err := providers.ProviderOptionalInt(input, "top_k"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "top_k must be at least 1.")
		}
		body["top_k"] = value
	}
	switch autocut := input["autocut"].(type) {
	case nil:
	case bool:
		body["autocut"] = autocut
	case int:
		if autocut < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "autocut must be at least 1.")
		}
		body["autocut"] = autocut
	case float64:
		if autocut != float64(int(autocut)) || autocut < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "autocut must be a positive integer.")
		}
		body["autocut"] = int(autocut)
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "autocut must be a boolean or a positive integer.")
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "alpha"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 || value > 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "alpha must be between 0 and 1.")
		}
		body["alpha"] = value
	}
	if value, ok := input["use_glossary"].(bool); ok {
		body["use_glossary"] = value
	} else if input["use_glossary"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "use_glossary must be a boolean.")
	}
	if value, ok := input["include_untagged"].(bool); ok {
		body["include_untagged"] = value
	} else if input["include_untagged"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "include_untagged must be a boolean.")
	}
	if tags, ok := input["tags"]; ok && tags != nil {
		items, ok := tags.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array of strings.")
		}
		values := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tags must contain non-empty strings.")
			}
			values = append(values, text)
		}
		if len(values) > 0 {
			body["tags"] = values
		}
	}

	return body, nil
}
