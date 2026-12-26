package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ahrefsBaseURL = "https://api.ahrefs.com/v3"

// AhrefsExecutor implements the Ahrefs Site Explorer, Keywords Explorer and
// subscription actions.
type AhrefsExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAhrefsExecutor() *AhrefsExecutor {
	return &AhrefsExecutor{}
}

func (e *AhrefsExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return ahrefsBaseURL
}

func (e *AhrefsExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *AhrefsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ahrefs", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	path := ""
	switch req.ActionID {
	case "ahrefs.get_limits_and_usage":
		path = "/subscription-info/limits-and-usage"
	case "ahrefs.get_site_explorer_metrics":
		path = "/site-explorer/metrics"
		if err := ahrefsTargetQuery(query, req.Input); err != nil {
			return nil, err
		}
		ahrefsOptionalStringQuery(query, req.Input, "mode", "mode")
		ahrefsOptionalStringQuery(query, req.Input, "country", "country")
		ahrefsOptionalStringQuery(query, req.Input, "protocol", "protocol")
		ahrefsOptionalStringQuery(query, req.Input, "volumeMode", "volume_mode")
	case "ahrefs.get_site_explorer_metrics_by_country":
		path = "/site-explorer/metrics-by-country"
		if err := ahrefsTargetQuery(query, req.Input); err != nil {
			return nil, err
		}
		ahrefsOptionalStringQuery(query, req.Input, "mode", "mode")
		ahrefsOptionalStringQuery(query, req.Input, "select", "select")
		ahrefsOptionalStringQuery(query, req.Input, "protocol", "protocol")
		ahrefsOptionalStringQuery(query, req.Input, "volumeMode", "volume_mode")
	case "ahrefs.get_keywords_overview":
		path = "/keywords-explorer/overview"
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		selectColumns, err := providers.ProviderInputString(req.Input, "select")
		if err != nil {
			return nil, err
		}
		query.Set("country", country)
		query.Set("select", selectColumns)
		ahrefsOptionalStringQuery(query, req.Input, "keywords", "keywords")
		ahrefsOptionalStringQuery(query, req.Input, "target", "target")
		ahrefsOptionalStringQuery(query, req.Input, "targetMode", "target_mode")
		ahrefsOptionalStringQuery(query, req.Input, "targetPosition", "target_position")
		ahrefsOptionalStringQuery(query, req.Input, "volumeMonthlyDateFrom", "volume_monthly_date_from")
		ahrefsOptionalStringQuery(query, req.Input, "volumeMonthlyDateTo", "volume_monthly_date_to")
		ahrefsOptionalStringQuery(query, req.Input, "where", "where")
		ahrefsOptionalStringQuery(query, req.Input, "orderBy", "order_by")
		for _, field := range []struct{ name, param string }{{"keywordListId", "keyword_list_id"}, {"limit", "limit"}, {"timeout", "timeout"}} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, field.name)
			if err != nil {
				return nil, err
			}
			if ok {
				if value < 1 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be greater than or equal to 1.", field.name)
				}
				query.Set(field.param, strconv.Itoa(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set("output", "json")

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL() + path + "?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := ahrefsPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}
	if status < 200 || status >= 300 {
		return nil, ahrefsStatusError(status, providers.ProviderRedactKey(ahrefsErrorMessage(payload), secret))
	}

	return ahrefsNormalize(payload), nil
}

func ahrefsTargetQuery(query url.Values, input map[string]any) error {
	target, err := providers.ProviderInputString(input, "target")
	if err != nil {
		return err
	}
	date, err := providers.ProviderInputString(input, "date")
	if err != nil {
		return err
	}
	query.Set("target", target)
	query.Set("date", date)

	return nil
}

func ahrefsOptionalStringQuery(query url.Values, input map[string]any, field, param string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(param, value)
	}
}

func ahrefsPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ahrefs returned invalid JSON.")
	}

	return payload, nil
}

func ahrefsNormalize(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		if data, present := record["data"]; present {
			return map[string]any{"data": data}
		}
	}

	return map[string]any{"data": payload}
}

func ahrefsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if itemRecord, ok := item.(map[string]any); ok {
				for _, field := range []string{"message", "detail"} {
					if text, ok := itemRecord[field].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}
	for _, field := range []string{"message", "error", "detail", "title"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func ahrefsStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Ahrefs request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
