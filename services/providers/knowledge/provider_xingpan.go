package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const xingpanAPIBaseURL = "https://www.xingpan.vip/astrology"

var xingpanZodiacSigns = []string{
	"aries", "taurus", "gemini", "cancer", "leo", "virgo",
	"libra", "scorpio", "sagittarius", "capricorn", "aquarius", "pisces",
}

var xingpanPaths = map[string]string{
	"xingpan.get_chart_config":             "/common/planetconfig",
	"xingpan.calculate_natal_chart":        "/chart/natal",
	"xingpan.calculate_comparison_chart":   "/chart/comparision",
	"xingpan.calculate_composite_chart":    "/chart/composite",
	"xingpan.calculate_synastry_chart":     "/chart/synastry",
	"xingpan.calculate_transit_chart":      "/chart/transit",
	"xingpan.calculate_solar_return_chart": "/chart/solarreturn",
	"xingpan.calculate_lunar_return_chart": "/chart/lunarreturn",
	"xingpan.get_daily_horoscope":          "/Horoscope/index",
}

type xingpanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewXingpanExecutor() *xingpanExecutor {
	return &xingpanExecutor{client: http.DefaultClient, baseURL: xingpanAPIBaseURL}
}

func (e *xingpanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := xingpanPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Xingpan", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range xingpanRequiredFields[req.ActionID] {
		if err := xingpanRequire(input, field); err != nil {
			return nil, err
		}
	}
	form, err := xingpanForm(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	form.Set("access_token", secret)
	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Form:    form,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(xingpanStatusError(status, providers.ProviderJSONErrorMessage(raw, "msg", "message", "error")), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Xingpan returned invalid JSON."), secret)
	}
	if req.ActionID == "xingpan.get_chart_config" {
		return map[string]any{"config": payload}, nil
	}
	if req.ActionID == "xingpan.get_daily_horoscope" {
		items, _ := payload.([]any)
		if items == nil {
			if record, ok := payload.(map[string]any); ok {
				items = []any{record}
			} else {
				items = []any{}
			}
		}
		return map[string]any{"horoscopes": items}, nil
	}
	return map[string]any{"chart": payload}, nil
}

var xingpanRequiredFields = map[string][]string{
	"xingpan.get_chart_config":             nil,
	"xingpan.get_daily_horoscope":          nil,
	"xingpan.calculate_natal_chart":        {"birth"},
	"xingpan.calculate_comparison_chart":   {"people"},
	"xingpan.calculate_composite_chart":    {"people"},
	"xingpan.calculate_synastry_chart":     {"people"},
	"xingpan.calculate_transit_chart":      {"birth", "transitDateTime"},
	"xingpan.calculate_solar_return_chart": {"birth", "returnReference"},
	"xingpan.calculate_lunar_return_chart": {"birth", "returnReference"},
}

func xingpanRequire(input map[string]any, field string) error {
	value, ok := input[field]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	}
	return nil
}

func xingpanStatusError(status int, message string) error {
	if message == "" {
		message = "Xingpan request failed"
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func xingpanForm(action string, input map[string]any) (url.Values, error) {
	form := url.Values{}
	if action == "xingpan.get_chart_config" {
		return form, nil
	}
	if action == "xingpan.get_daily_horoscope" {
		if date := providers.ProviderOptionalString(input, "date"); date != "" {
			form.Set("date", strings.ReplaceAll(date, "-", ""))
		}
		if sign := providers.ProviderOptionalString(input, "sign"); sign != "" {
			index := -1
			for i, candidate := range xingpanZodiacSigns {
				if candidate == strings.ToLower(sign) {
					index = i
					break
				}
			}
			if index < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sign must be a valid zodiac sign.")
			}
			form.Set("sign", strconv.Itoa(index+1))
		}
		return form, nil
	}

	for _, rule := range []struct{ field, key string }{
		{"planets", "planets[]"}, {"asteroids", "planet_xs[]"},
		{"virtualPoints", "virtual[]"}, {"fixedStars", "planet_xf[]"},
	} {
		items, _, err := providers.ProviderStringList(input, rule.field)
		if err != nil {
			return nil, err
		}
		if rule.field == "planets" && len(items) == 0 {
			items = []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"}
		}
		for _, item := range items {
			form.Add(rule.key, item)
		}
	}
	houseSystem := "K"
	if value := providers.ProviderOptionalString(input, "houseSystem"); value != "" {
		houseSystem = strings.ToUpper(value)
	}
	form.Set("h_sys", houseSystem)
	switch providers.ProviderOptionalString(input, "chartStyle") {
	case "basic":
		form.Set("svg_type", "1")
	case "advanced":
		form.Set("svg_type", "0")
	default:
		form.Set("svg_type", "-1")
	}
	if orbs, ok := input["aspectOrbs"].(map[string]any); ok {
		angles := make([]string, 0, len(orbs))
		for angle := range orbs {
			angles = append(angles, angle)
		}
		sort.Strings(angles)
		for _, angle := range angles {
			degrees, err := strconv.ParseFloat(strings.TrimSpace(angle), 64)
			if err != nil || degrees < 0 || degrees > 180 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "aspectOrbs keys must be angles between 0 and 180 degrees.")
			}
			form.Set("phase["+strconv.FormatFloat(degrees, 'f', -1, 64)+"]", providers.ProviderStringValue(orbs[angle]))
		}
	}

	if people, ok := input["people"].([]any); ok {
		for index, raw := range people {
			birth, ok := raw.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "people.%d must be an object.", index)
			}
			if err := xingpanAppendBirth(form, birth, "user_list["+strconv.Itoa(index)+"]"); err != nil {
				return nil, err
			}
		}
		return form, nil
	}
	birth, err := xingpanBirthObject(input, "birth")
	if err != nil {
		return nil, err
	}
	if err := xingpanAppendBirth(form, birth, ""); err != nil {
		return nil, err
	}
	if action == "xingpan.calculate_solar_return_chart" || action == "xingpan.calculate_lunar_return_chart" {
		reference, err := xingpanBirthObject(input, "returnReference")
		if err != nil {
			return nil, err
		}
		if _, ok := reference["birthday"]; !ok {
			reference["birthday"] = reference["dateTime"]
		}
		if err := xingpanAppendBirth(form, reference, "user_list[1]"); err != nil {
			return nil, err
		}
	}
	if action == "xingpan.calculate_transit_chart" {
		transitDateTime, err := providers.ProviderInputString(input, "transitDateTime")
		if err != nil {
			return nil, err
		}
		form.Set("transitday", strings.ReplaceAll(transitDateTime, "T", " "))
	}
	if action == "xingpan.calculate_natal_chart" {
		if input["includeCorpus"] == true {
			form.Set("is_corpus", "1")
		} else {
			form.Set("is_corpus", "0")
		}
		if input["includeAspectPatterns"] == true {
			form.Set("asp", "1")
		} else {
			form.Set("asp", "0")
		}
	}
	return form, nil
}

func xingpanBirthObject(input map[string]any, field string) (map[string]any, error) {
	birth, ok := input[field].(map[string]any)
	if !ok || len(birth) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", field)
	}
	return birth, nil
}

func xingpanAppendBirth(form url.Values, birth map[string]any, prefix string) error {
	birthday, err := providers.ProviderInputString(birth, "birthday")
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s birthday is required.", prefix)
	}
	longitude, ok, err := providers.ProviderOptionalNumber(birth, "longitude")
	if err != nil || !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s longitude is required.", prefix)
	}
	latitude, ok, err := providers.ProviderOptionalNumber(birth, "latitude")
	if err != nil || !ok {
		return contract.Errorf(contract.ErrInvalidInput, "%s latitude is required.", prefix)
	}
	key := func(name string) string {
		if prefix == "" {
			return name
		}
		return prefix + "[" + name + "]"
	}
	form.Set(key("birthday"), birthday)
	form.Set(key("longitude"), strconv.FormatFloat(longitude, 'f', -1, 64))
	form.Set(key("latitude"), strconv.FormatFloat(latitude, 'f', -1, 64))
	if tz, ok, err := providers.ProviderOptionalNumber(birth, "timezone"); err == nil && ok {
		form.Set(key("tz"), strconv.FormatFloat(tz, 'f', -1, 64))
	}
	return nil
}
