package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const insitesBaseURL = "https://api.insites.com/api/v1"

// insitesExecutor implements Insites audit start, fetch and list actions.
type insitesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInsitesExecutor() *insitesExecutor {
	return &insitesExecutor{client: http.DefaultClient, baseURL: insitesBaseURL}
}

func (e *insitesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path string
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "insites.start_audit":
		if _, err := providers.ProviderInputString(input, "url"); err != nil {
			return nil, err
		}
		if err := insitesValidateStart(input); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/report", insitesStartBody(input)
	case "insites.get_audit":
		id, err := providers.ProviderInputString(input, "reportId")
		if err != nil {
			return nil, err
		}
		path = "/report/" + providers.JSEncode(id)
		insitesAddQuery(input, query, []struct{ field, key string }{
			{"includeDatasets", "include_datasets"}, {"availableVersions", "available_versions"},
			{"versionId", "version_id"}, {"staging", "staging"}, {"categories", "categories"},
			{"percentiles", "percentiles"},
		})
	case "insites.get_llm_audit":
		id, err := providers.ProviderInputString(input, "reportId")
		if err != nil {
			return nil, err
		}
		path = "/llm/report-fetch/" + providers.JSEncode(id)
	case "insites.list_audits":
		path = "/reports"
		if err := insitesListQuery(input, query); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Insites", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := insitesPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, insitesMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Insites returned invalid audit data.")
	}
	switch req.ActionID {
	case "insites.start_audit":
		return map[string]any{
			"status":   insitesRequiredString(record, "status"),
			"reportId": insitesRequiredString(record, "reportId"),
		}, nil
	case "insites.get_audit", "insites.get_llm_audit":
		report := record["report"]
		if _, ok := report.(map[string]any); !ok {
			report = nil
		}
		return map[string]any{
			"status":       insitesRequiredString(record, "status"),
			"reportStatus": insitesRequiredString(record, "report_status"),
			"report":       report,
		}, nil
	default:
		reports, ok := record["reports"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Insites returned an invalid audit list.")
		}
		for _, item := range reports {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Insites returned an invalid audit list.")
			}
		}
		return map[string]any{"status": insitesRequiredString(record, "status"), "reports": reports}, nil
	}
}

func insitesValidateStart(input map[string]any) error {
	if priority := providers.ProviderOptionalString(input, "priority"); priority != "" && priority != "normal" && priority != "batch" {
		return contract.Errorf(contract.ErrInvalidInput, "priority must be normal or batch.")
	}
	if dedupe := providers.ProviderOptionalString(input, "dedupeMethod"); dedupe != "" && dedupe != "none" && dedupe != "match_hostname" {
		return contract.Errorf(contract.ErrInvalidInput, "dedupeMethod must be none or match_hostname.")
	}
	if country := providers.ProviderOptionalString(input, "countryCode"); country != "" && len(country) < 2 {
		return contract.Errorf(contract.ErrInvalidInput, "countryCode must be at least 2 characters.")
	}
	if pages, ok, err := providers.ProviderOptionalInt(input, "pagesToAnalyze"); err != nil {
		return err
	} else if ok && pages < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "pagesToAnalyze must be at least 1.")
	}
	return nil
}

func insitesStartBody(input map[string]any) map[string]any {
	fields := []struct{ field, key string }{
		{"url", "url"}, {"priority", "priority"}, {"dedupeMethod", "dedupe_method"},
		{"customerName", "customer_name"}, {"customerEmail", "customer_email"}, {"businessName", "name"},
		{"phone", "phone"}, {"address", "address"}, {"buildingNumber", "number"}, {"street", "street"},
		{"city", "city"}, {"state", "state"}, {"postalCode", "zip"}, {"countryCode", "country_code"},
		{"latitude", "lat"}, {"longitude", "lng"}, {"googlePlaceId", "google_place_id"},
		{"products", "products"}, {"locations", "locations"}, {"competitorReportId", "is_competitor_of"},
		{"pagesToAnalyze", "pages_to_analyse"}, {"generateKeywords", "generate_keywords"},
	}
	body := map[string]any{}
	for _, item := range fields {
		if value, ok := input[item.field]; ok && value != nil {
			body[item.key] = value
		}
	}
	return body
}

func insitesAddQuery(input map[string]any, query url.Values, fields []struct{ field, key string }) {
	for _, item := range fields {
		if value, exists := input[item.field]; exists && value != nil {
			query.Set(item.key, providers.ProviderStringValue(value))
		}
	}
}

func insitesListQuery(input map[string]any, query url.Values) error {
	if orderBy := providers.ProviderOptionalString(input, "orderBy"); orderBy != "" {
		switch orderBy {
		case "id", "user_email", "report_hash", "run_date", "overall_score", "overall":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "orderBy is not valid.")
		}
		orderDir := providers.ProviderOptionalString(input, "orderDirection")
		if orderDir == "" {
			orderDir = "desc"
		}
		if orderDir != "asc" && orderDir != "desc" {
			return contract.Errorf(contract.ErrInvalidInput, "orderDirection must be asc or desc.")
		}
		encoded, err := json.Marshal([]any{map[string]string{orderBy: orderDir}})
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "orderBy is not serializable.")
		}
		query.Set("order", string(encoded))
	}
	if filters, ok := input["filters"]; ok && filters != nil {
		items, ok := filters.([]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "filters must be an array.")
		}
		encoded, err := json.Marshal(items)
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "filters are not serializable.")
		}
		query.Set("filter", string(encoded))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return err
	} else if ok {
		if offset < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "offset must be at least 0.")
		}
		query.Set("offset", strconv.Itoa(offset))
	}
	if listID := providers.ProviderOptionalString(input, "listId"); listID != "" {
		if len(listID) < 32 {
			return contract.Errorf(contract.ErrInvalidInput, "listId must be at least 32 characters.")
		}
		query.Set("list_id", listID)
	}
	if historic, ok := input["includeHistoric"].(bool); ok {
		query.Set("include_historic", strconv.FormatBool(historic))
	}
	return nil
}

func insitesPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func insitesRequiredString(record map[string]any, key string) string {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func insitesMessage(payload any, status int) string {
	switch value := payload.(type) {
	case string:
		return value
	case map[string]any:
		if text := insitesRequiredString(value, "message"); text != "" {
			return text
		}
		if nested, ok := value["error"].(map[string]any); ok {
			if text := insitesRequiredString(nested, "message"); text != "" {
				return text
			}
		}
	}
	return "Insites request failed with HTTP " + strconv.Itoa(status)
}
