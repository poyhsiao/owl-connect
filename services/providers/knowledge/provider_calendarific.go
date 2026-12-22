package knowledge

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const calendarificBaseURL = "https://calendarific.com/api/v2"

// calendarificExecutor implements the Calendarific holiday actions.
type calendarificExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCalendarificExecutor() *calendarificExecutor {
	return &calendarificExecutor{client: http.DefaultClient, baseURL: calendarificBaseURL}
}

func (e *calendarificExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Calendarific", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	switch req.ActionID {
	case "calendarific.list_supported_countries":
		path = "/countries"
	case "calendarific.list_supported_languages":
		path = "/languages"
	case "calendarific.get_holidays":
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		country = strings.ToUpper(strings.TrimSpace(country))
		if len(country) != 2 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "country must be a two-letter ISO country code.")
		}
		year, hasYear, err := providers.ProviderOptionalInt(req.Input, "year")
		if err != nil {
			return nil, err
		}
		if !hasYear || year < 1900 || year > 2049 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "year must be an integer between 1900 and 2049.")
		}
		params.Set("country", country)
		params.Set("year", strconv.Itoa(year))
		for name, maximum := range map[string]int{"month": 12, "day": 31} {
			value, ok, err := providers.ProviderOptionalInt(req.Input, name)
			if err != nil {
				return nil, err
			}
			if ok {
				if value < 1 || value > maximum {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s is out of range.", name)
				}
				params.Set(name, strconv.Itoa(value))
			}
		}
		if value := providers.ProviderOptionalString(req.Input, "location"); strings.TrimSpace(value) != "" {
			params.Set("location", strings.TrimSpace(value))
		}
		if value := providers.ProviderOptionalString(req.Input, "language"); strings.TrimSpace(value) != "" {
			params.Set("language", strings.TrimSpace(value))
		}
		if types := calendarificStringList(req.Input["type"]); len(types) > 0 {
			params.Set("type", strings.Join(types, ","))
		}
		if uuid, ok := req.Input["uuid"].(bool); ok {
			params.Set("uuid", strconv.FormatBool(uuid))
		}
		path = "/holidays"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, calendarificResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Calendarific returned an invalid response.")
	}
	response, _ := object["response"].(map[string]any)
	if response == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Calendarific returned an invalid response envelope.")
	}

	switch req.ActionID {
	case "calendarific.list_supported_countries":
		return map[string]any{
			"meta":      calendarificMeta(object["meta"]),
			"countries": calendarificCountries(response["countries"]),
		}, nil
	case "calendarific.list_supported_languages":
		return map[string]any{
			"meta":      calendarificMeta(object["meta"]),
			"languages": calendarificLanguages(response["languages"]),
		}, nil
	default:
		return map[string]any{
			"meta":     calendarificMeta(object["meta"]),
			"holidays": calendarificHolidays(response["holidays"]),
		}, nil
	}
}

func calendarificResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message, _ = object["error"].(string)
		if meta, ok := object["meta"].(map[string]any); ok {
			if detail, _ := meta["error_detail"].(string); detail != "" {
				message = detail
			} else if text, _ := meta["error_message"].(string); text != "" {
				message = text
			}
		}
	}
	if strings.TrimSpace(message) == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}

func calendarificMeta(value any) map[string]any {
	meta, _ := value.(map[string]any)
	code := float64(200)
	if number, ok := meta["code"].(float64); ok {
		code = number
	}

	return map[string]any{"code": code}
}

func calendarificCountries(value any) []any {
	items, _ := value.([]any)
	countries := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		countries = append(countries, map[string]any{
			"name":               providers.ProviderStringOrEmpty(object["country_name"]),
			"isoCode":            providers.ProviderStringOrEmpty(object["iso-3166"]),
			"totalHolidays":      providers.ProviderNullableNumber(object["total_holidays"]),
			"supportedLanguages": providers.ProviderNullableNumber(object["supported_languages"]),
			"raw":                object,
		})
	}

	return countries
}

func calendarificLanguages(value any) []any {
	items, _ := value.([]any)
	languages := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		languages = append(languages, map[string]any{
			"code": providers.ProviderStringOrEmpty(object["key"]),
			"name": providers.ProviderStringOrEmpty(object["value"]),
			"raw":  object,
		})
	}

	return languages
}

func calendarificHolidays(value any) []any {
	items, _ := value.([]any)
	holidays := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		date, _ := object["date"].(map[string]any)
		datetime, _ := date["datetime"].(map[string]any)
		types := calendarificStringList(object["type"])
		var primary any
		if len(types) > 0 {
			primary = types[0]
		}
		holidays = append(holidays, map[string]any{
			"name":        providers.ProviderStringOrEmpty(object["name"]),
			"description": providers.ProviderNullableString(object["description"]),
			"dateIso":     providers.ProviderNullableString(date["iso"]),
			"date": map[string]any{
				"iso": providers.ProviderNullableString(date["iso"]),
				"datetime": map[string]any{
					"year":  providers.ProviderNullableNumber(datetime["year"]),
					"month": providers.ProviderNullableNumber(datetime["month"]),
					"day":   providers.ProviderNullableNumber(datetime["day"]),
				},
			},
			"type":        types,
			"primaryType": primary,
			"locations":   providers.ProviderNullableString(object["locations"]),
			"states":      providers.ProviderNullableString(object["states"]),
			"uuid":        providers.ProviderNullableString(object["uuid"]),
			"raw":         object,
		})
	}

	return holidays
}

func calendarificStringList(value any) []string {
	items, _ := value.([]any)
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}

	return values
}
