package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const clinicalKeyAPIBaseURL = "https://api.elsevier.com/sushi/r51"
const clinicalKeyPlatformCode = "ck"

type clinicalKeyCredential struct {
	RequestorID string `json:"requestorId"`
	CustomerID  string `json:"customerId"`
}

// clinicalKeyExecutor implements the ClinicalKey COUNTER 5.1 reads.
type clinicalKeyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClinicalKeyExecutor() *clinicalKeyExecutor {
	return &clinicalKeyExecutor{client: http.DefaultClient, baseURL: clinicalKeyAPIBaseURL}
}

func (e *clinicalKeyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "clinicalkey.get_service_status", "clinicalkey.list_reports", "clinicalkey.list_members", "clinicalkey.get_usage_report":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ClinicalKey", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	var credential clinicalKeyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClinicalKey Connection credential must be JSON with requestorId and customerId.")
	}
	credential.RequestorID = strings.TrimSpace(credential.RequestorID)
	credential.CustomerID = strings.TrimSpace(credential.CustomerID)
	if credential.RequestorID == "" || credential.CustomerID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClinicalKey Connection credential needs requestorId and customerId.")
	}

	query := url.Values{}
	query.Set("requestor_id", credential.RequestorID)
	query.Set("customer_id", credential.CustomerID)
	query.Set("api_key", auth.QueryValue)
	query.Set("platform", clinicalKeyPlatformCode)

	switch req.ActionID {
	case "clinicalkey.get_service_status":
		payload, err := e.request(ctx, "/status", query, secret)
		if err != nil {
			return nil, err
		}
		status, err := clinicalKeyObjectArray(payload, "ClinicalKey COUNTER service status")
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": status}, nil
	case "clinicalkey.list_reports":
		payload, err := e.request(ctx, "/reports", query, secret)
		if err != nil {
			return nil, err
		}
		reports, err := clinicalKeyObjectArray(payload, "ClinicalKey COUNTER report list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"reports": reports}, nil
	case "clinicalkey.list_members":
		payload, err := e.request(ctx, "/members", query, secret)
		if err != nil {
			return nil, err
		}
		members, err := clinicalKeyObjectArray(payload, "ClinicalKey COUNTER member list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"members": members}, nil
	case "clinicalkey.get_usage_report":
		reportID, err := providers.ProviderInputString(req.Input, "reportId")
		if err != nil {
			return nil, err
		}
		beginDate, err := providers.ProviderInputString(req.Input, "beginDate")
		if err != nil {
			return nil, err
		}
		endDate, err := providers.ProviderInputString(req.Input, "endDate")
		if err != nil {
			return nil, err
		}
		begin, err := time.Parse("2006-01-02", beginDate)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "beginDate must use YYYY-MM-DD format.")
		}
		end, err := time.Parse("2006-01-02", endDate)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "endDate must use YYYY-MM-DD format.")
		}
		if begin.After(end) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "beginDate must be on or before endDate.")
		}
		query.Set("begin_date", beginDate)
		query.Set("end_date", endDate)
		for field, name := range map[string]string{
			"dataTypes":          "data_type",
			"accessTypes":        "access_type",
			"accessMethods":      "access_method",
			"metricTypes":        "metric_type",
			"yearsOfPublication": "yop",
			"attributesToShow":   "attributes_to_show",
		} {
			value, present, err := clinicalKeyFilter(req.Input, field)
			if err != nil {
				return nil, err
			}
			if present {
				query.Set(name, value)
			}
		}
		if value, present := req.Input["granularity"]; present && value != nil {
			granularity, ok := value.(string)
			if !ok || (granularity != "Month" && granularity != "Totals") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "granularity must be one of Month, Totals.")
			}
			query.Set("granularity", granularity)
		}
		for field, name := range map[string]string{"database": "database", "itemId": "item_id"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(name, value)
			}
		}
		payload, err := e.request(ctx, "/reports/"+providers.JSEncode(strings.ToLower(reportID)), query, secret)
		if err != nil {
			return nil, err
		}
		report, err := clinicalKeyObject(payload, "ClinicalKey COUNTER usage report")
		if err != nil {
			return nil, err
		}
		return map[string]any{"report": report}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *clinicalKeyExecutor) request(ctx context.Context, path string, query url.Values, secret string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	text := strings.TrimSpace(string(raw))
	var payload any
	var parseErr error
	if text != "" {
		payload, parseErr = providers.ProviderJSONValue(raw)
		if parseErr != nil {
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(clinicalKeyErrorMessage(payload, status), secret)
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(status, message)
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClinicalKey returned invalid JSON.")
	}

	return payload, nil
}

func clinicalKeyFilter(input map[string]any, field string) (string, bool, error) {
	value, ok := input[field]
	if !ok || value == nil {
		return "", false, nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", field)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" || strings.Contains(text, "|") {
			return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of non-empty strings without the | separator.", field)
		}
		parts = append(parts, strings.TrimSpace(text))
	}

	return strings.Join(parts, "|"), true, nil
}

func clinicalKeyObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned invalid JSON.", label)
	}

	return record, nil
}

func clinicalKeyObjectArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned invalid JSON.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s returned an invalid item.", label)
		}
	}

	return items, nil
}

func clinicalKeyErrorMessage(payload any, status int) string {
	if message := clinicalKeyFindMessage(payload); message != "" {
		return message
	}

	return fmt.Sprintf("ClinicalKey COUNTER request failed with status %d.", status)
}

func clinicalKeyFindMessage(payload any) string {
	switch typed := payload.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"Message", "message", "error", "detail", "statusText"} {
			if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		for _, value := range typed {
			if message := clinicalKeyFindMessage(value); message != "" {
				return message
			}
		}
	}

	return ""
}
