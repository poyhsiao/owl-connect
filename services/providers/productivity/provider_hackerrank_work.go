package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hackerrankWorkAPIBaseURL = "https://www.hackerrank.com/x/api/v3"

type hackerrankWorkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHackerrankWorkExecutor() *hackerrankWorkExecutor {
	return &hackerrankWorkExecutor{client: http.DefaultClient, baseURL: hackerrankWorkAPIBaseURL}
}

func (e *hackerrankWorkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HackerRank Work", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query := "", url.Values{}
	switch req.ActionID {
	case "hackerrank_work.list_tests":
		path = "/tests"
		hackerrankWorkPaginationQuery(query, req.Input)
	case "hackerrank_work.get_test":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/tests/" + providers.JSEncode(id)
		hackerrankWorkAdditionalFields(query, req.Input["additional_fields"])
	case "hackerrank_work.list_test_candidates":
		testID, err := providers.ProviderInputString(req.Input, "test_id")
		if err != nil {
			return nil, err
		}
		path = "/tests/" + providers.JSEncode(testID) + "/candidates"
		hackerrankWorkPaginationQuery(query, req.Input)
	case "hackerrank_work.search_test_candidates":
		testID, err := providers.ProviderInputString(req.Input, "test_id")
		if err != nil {
			return nil, err
		}
		search, err := providers.ProviderInputString(req.Input, "search")
		if err != nil {
			return nil, err
		}
		path = "/tests/" + providers.JSEncode(testID) + "/candidates/search"
		query.Set("search", search)
		hackerrankWorkPaginationQuery(query, req.Input)
	case "hackerrank_work.get_test_candidate":
		testID, err := providers.ProviderInputString(req.Input, "test_id")
		if err != nil {
			return nil, err
		}
		candidateID, err := providers.ProviderInputString(req.Input, "candidate_id")
		if err != nil {
			return nil, err
		}
		path = "/tests/" + providers.JSEncode(testID) + "/candidates/" + providers.JSEncode(candidateID)
		hackerrankWorkAdditionalFields(query, req.Input["additional_fields"])
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(hackerrankWorkErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HackerRank Work response must be an object.")
	}

	switch req.ActionID {
	case "hackerrank_work.list_tests", "hackerrank_work.list_test_candidates", "hackerrank_work.search_test_candidates":
		key := "tests"
		if req.ActionID != "hackerrank_work.list_tests" {
			key = "candidates"
		}
		return map[string]any{key: record["data"], "pagination": hackerrankWorkPagination(record)}, nil
	case "hackerrank_work.get_test":
		resource, _ := record["data"].(map[string]any)
		if resource == nil {
			resource = record
		}
		return map[string]any{"test": resource}, nil
	case "hackerrank_work.get_test_candidate":
		resource, _ := record["data"].(map[string]any)
		if resource == nil {
			resource = record
		}
		return map[string]any{"candidate": resource}, nil
	default:
		return record, nil
	}
}

func hackerrankWorkPaginationQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"limit", "offset"} {
		if text := hackerrankWorkScalar(input[key]); text != "" {
			query.Set(key, text)
		}
	}
}

func hackerrankWorkAdditionalFields(query url.Values, value any) {
	list, ok := value.([]any)
	if !ok {
		return
	}
	fields := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			fields = append(fields, strings.TrimSpace(text))
		}
	}
	if len(fields) > 0 {
		query.Set("additional_fields", strings.Join(fields, ","))
	}
}

func hackerrankWorkPagination(record map[string]any) map[string]any {
	links := map[string]any{
		"page_total": record["page_total"], "offset": record["offset"],
		"previous": hackerrankWorkString(record["previous"]),
		"next":     hackerrankWorkString(record["next"]),
		"first":    hackerrankWorkString(record["first"]),
		"last":     hackerrankWorkString(record["last"]),
	}
	if total, ok := record["total"].(string); ok && total != "" {
		links["total"] = total
	} else if text := hackerrankWorkScalar(record["total"]); text != "" {
		links["total"] = text
	} else if items, ok := record["data"].([]any); ok {
		links["total"] = fmt.Sprint(len(items))
	} else {
		links["total"] = "0"
	}

	return links
}

func hackerrankWorkString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}

	return ""
}

func hackerrankWorkScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return fmt.Sprint(typed)
	case float64:
		return fmt.Sprint(int64(typed))
	default:
		return providers.ProviderStringValue(value)
	}
}

func hackerrankWorkErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if text := hackerrankWorkErrorMessage(errors[0], status); text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("hackerrank_work request failed with status %d", status)
}
