package security

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hybridAnalysisBaseURL = "https://hybrid-analysis.com/api/v2"

// hybridAnalysisExecutor implements Hybrid Analysis key, search, overview and report actions.
type hybridAnalysisExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHybridAnalysisExecutor() *hybridAnalysisExecutor {
	return &hybridAnalysisExecutor{client: http.DefaultClient, baseURL: hybridAnalysisBaseURL}
}

func (e *hybridAnalysisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, query := "", ""
	switch req.ActionID {
	case "hybrid_analysis.get_current_key":
		path = "/key/current"
	case "hybrid_analysis.search_hash":
		hash, err := providers.ProviderInputString(req.Input, "hash")
		if err != nil {
			return nil, err
		}
		path, query = "/search/hash", "hash="+providers.JSEncode(hash)
	case "hybrid_analysis.get_overview":
		sha, err := providers.ProviderInputString(req.Input, "sha256")
		if err != nil {
			return nil, err
		}
		path = "/overview/" + providers.JSEncode(sha)
	case "hybrid_analysis.get_report_state":
		id, err := providers.ProviderInputString(req.Input, "reportId")
		if err != nil {
			return nil, err
		}
		path = "/report/" + providers.JSEncode(id) + "/state"
	case "hybrid_analysis.get_report_summary":
		id, err := providers.ProviderInputString(req.Input, "reportId")
		if err != nil {
			return nil, err
		}
		path = "/report/" + providers.JSEncode(id) + "/summary"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hybrid Analysis", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if query != "" {
		target += "?" + query
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := hybridAnalysisPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, hybridAnalysisMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hybrid Analysis returned an invalid response.")
	}
	switch req.ActionID {
	case "hybrid_analysis.get_current_key":
		return map[string]any{
			"authLevel":     hybridAnalysisNullInt(record["auth_level"]),
			"authLevelName": hybridAnalysisNullString(record["auth_level_name"]),
		}, nil
	case "hybrid_analysis.search_hash":
		sha256s, ok := record["sha256s"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hybrid Analysis sha256s is invalid.")
		}
		for _, item := range sha256s {
			if _, ok := item.(string); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Hybrid Analysis sha256s is invalid.")
			}
		}
		reports, ok := record["reports"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hybrid Analysis reports is invalid.")
		}
		for _, item := range reports {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Hybrid Analysis reports is invalid.")
			}
		}
		return map[string]any{"sha256s": sha256s, "reports": reports}, nil
	case "hybrid_analysis.get_overview":
		return map[string]any{"overview": record}, nil
	case "hybrid_analysis.get_report_state":
		return map[string]any{"state": record}, nil
	default:
		return map[string]any{"summary": record}, nil
	}
}

func hybridAnalysisNullInt(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}
	return int(number)
}

func hybridAnalysisNullString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func hybridAnalysisPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func hybridAnalysisMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Hybrid Analysis request failed with HTTP " + strconv.Itoa(status)
}
