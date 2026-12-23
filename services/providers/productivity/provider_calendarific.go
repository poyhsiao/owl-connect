package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const calendarificAPIBaseURL = "https://calendarific.com/api/v2"

// calendarificExecutor implements the Calendarific country, language and
// holiday lookups.
type calendarificExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCalendarificExecutor() *calendarificExecutor {
	return &calendarificExecutor{client: http.DefaultClient, baseURL: calendarificAPIBaseURL}
}

func (e *calendarificExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "calendarific.list_supported_countries",
		"calendarific.list_supported_languages",
		"calendarific.get_holidays":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Calendarific", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := "/countries"
	params := url.Values{}
	switch req.ActionID {
	case "calendarific.list_supported_languages":
		path = "/languages"
	case "calendarific.get_holidays":
		path = "/holidays"
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		params.Set("country", strings.ToUpper(strings.TrimSpace(country)))
		year, ok, err := providers.ProviderOptionalInt(req.Input, "year")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "year is required")
		}
		params.Set("year", strconv.Itoa(year))
		if month, ok, err := providers.ProviderOptionalInt(req.Input, "month"); err != nil {
			return nil, err
		} else if ok {
			params.Set("month", strconv.Itoa(month))
		}
		if day, ok, err := providers.ProviderOptionalInt(req.Input, "day"); err != nil {
			return nil, err
		} else if ok {
			params.Set("day", strconv.Itoa(day))
		}
		if location := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "location")); location != "" {
			params.Set("location", location)
		}
		if holidayTypes := calendarificStringList(req.Input["type"]); len(holidayTypes) > 0 {
			params.Set("type", strings.Join(holidayTypes, ","))
		}
		if language := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "language")); language != "" {
			params.Set("language", language)
		}
		if value, ok := req.Input["uuid"].(bool); ok {
			params.Set("uuid", strconv.FormatBool(value))
		}
	}

	payload, err := e.request(ctx, path, auth.QueryValue, params)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	response, err := calendarificResponseRecord(payload)
	if err != nil {
		return nil, err
	}
	meta := calendarificMeta(payload)

	switch req.ActionID {
	case "calendarific.list_supported_countries":
		return map[string]any{"meta": meta, "countries": calendarificCountries(response["countries"])}, nil
	case "calendarific.list_supported_languages":
		return map[string]any{"meta": meta, "languages": calendarificLanguages(response["languages"])}, nil
	default:
		return map[string]any{"meta": meta, "holidays": calendarificHolidays(response["holidays"])}, nil
	}
}

func (e *calendarificExecutor) request(ctx context.Context, path, apiKey string, params url.Values) (any, error) {
	base := strings.TrimRight(e.baseURL, "/")
	requestURL := base + path
	query := url.Values{}
	query.Set("api_key", apiKey)
	for key, values := range params {
		query[key] = values
	}
	requestURL += "?" + query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    requestURL,
	})
	if err != nil {
		return nil, err
	}
	var payload any
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Calendarific returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := calendarificErrorMessage(payload)
		if message == "" {
			message = "Calendarific request failed with status " + strconv.Itoa(status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Calendarific returned an invalid payload")
	}

	return payload, nil
}

func calendarificResponseRecord(payload any) (map[string]any, error) {
	object, _ := payload.(map[string]any)
	response, ok := object["response"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Calendarific response envelope is missing")
	}

	return response, nil
}

func calendarificMeta(payload any) map[string]any {
	object, _ := payload.(map[string]any)
	meta, _ := object["meta"].(map[string]any)
	code, ok := calendarificInt(meta["code"])
	if !ok {
		code = 200
	}

	return map[string]any{"code": code}
}

func calendarificErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, _ := payload.(map[string]any)
	if text, ok := object["error"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	meta, _ := object["meta"].(map[string]any)
	for _, key := range []string{"error_detail", "error_message"} {
		if text, ok := meta[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func calendarificCountries(value any) []any {
	items, _ := value.([]any)
	countries := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		totalHolidays, totalOK := calendarificInt(record["total_holidays"])
		supportedLanguages, languagesOK := calendarificInt(record["supported_languages"])
		var total any
		if totalOK {
			total = totalHolidays
		}
		var languages any
		if languagesOK {
			languages = supportedLanguages
		}
		name, _ := record["country_name"].(string)
		isoCode, _ := record["iso-3166"].(string)
		countries = append(countries, map[string]any{
			"name":               name,
			"isoCode":            isoCode,
			"totalHolidays":      total,
			"supportedLanguages": languages,
			"raw":                record,
		})
	}

	return countries
}

func calendarificLanguages(value any) []any {
	items, _ := value.([]any)
	languages := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		code, _ := record["key"].(string)
		name, _ := record["value"].(string)
		languages = append(languages, map[string]any{"code": code, "name": name, "raw": record})
	}

	return languages
}

func calendarificHolidays(value any) []any {
	items, _ := value.([]any)
	holidays := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		date, _ := record["date"].(map[string]any)
		datetime, _ := date["datetime"].(map[string]any)
		holidayTypes := []any{}
		if rawTypes, ok := record["type"].([]any); ok {
			for _, entry := range rawTypes {
				if text, ok := entry.(string); ok {
					holidayTypes = append(holidayTypes, text)
				}
			}
		}
		var primaryType any
		if len(holidayTypes) > 0 {
			primaryType = holidayTypes[0]
		}
		year, yearOK := calendarificInt(datetime["year"])
		month, monthOK := calendarificInt(datetime["month"])
		day, dayOK := calendarificInt(datetime["day"])
		var yearValue, monthValue, dayValue any
		if yearOK {
			yearValue = year
		}
		if monthOK {
			monthValue = month
		}
		if dayOK {
			dayValue = day
		}
		iso := calendarificNullableString(date["iso"])
		holidays = append(holidays, map[string]any{
			"name":        calendarificNullableString(record["name"]),
			"description": calendarificNullableString(record["description"]),
			"dateIso":     iso,
			"date": map[string]any{
				"iso": iso,
				"datetime": map[string]any{
					"year":  yearValue,
					"month": monthValue,
					"day":   dayValue,
				},
			},
			"type":        holidayTypes,
			"primaryType": primaryType,
			"locations":   calendarificNullableString(record["locations"]),
			"states":      calendarificNullableString(record["states"]),
			"uuid":        calendarificNullableString(record["uuid"]),
			"raw":         record,
		})
	}

	return holidays
}

func calendarificNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func calendarificStringList(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			continue
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			result = append(result, trimmed)
		}
	}

	return result
}

func calendarificInt(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		return int(number), true
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	case json.Number:
		if parsed, err := number.Int64(); err == nil {
			return int(parsed), true
		}
	}

	return 0, false
}
