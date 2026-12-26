package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const roxyapiBaseURL = "https://roxyapi.com/api/v2"

type roxyapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRoxyapiExecutor() *roxyapiExecutor {
	return &roxyapiExecutor{client: http.DefaultClient, baseURL: roxyapiBaseURL}
}

type roxyapiRoute struct {
	method    string
	path      string
	pathKeys  []string
	queryKeys []string
}

var roxyapiRoutes = map[string]roxyapiRoute{
	"get_forecast_timeline":        {method: http.MethodPost, path: "/forecast/timeline", queryKeys: []string{"lang"}},
	"get_forecast_digest":          {method: http.MethodPost, path: "/forecast/digest", queryKeys: []string{"lang"}},
	"get_bazi_luck_pillars":        {method: http.MethodPost, path: "/chinese-astrology/bazi/luck-pillars", queryKeys: []string{"lang"}},
	"get_bazi_day_master_strength": {method: http.MethodPost, path: "/chinese-astrology/bazi/day-master", queryKeys: []string{"lang"}},
	"get_bazi_annual_forecast":     {method: http.MethodPost, path: "/chinese-astrology/bazi/annual-forecast", queryKeys: []string{"lang"}},
	"convert_lunar_date":           {method: http.MethodPost, path: "/chinese-astrology/calendar/lunar-date", queryKeys: []string{"lang"}},
	"get_almanac_day":              {path: "/chinese-astrology/calendar/day/{date}", pathKeys: []string{"date"}, queryKeys: []string{"lang"}},
	"find_auspicious_days":         {method: http.MethodPost, path: "/chinese-astrology/calendar/auspicious-days", queryKeys: []string{"lang"}},
	"get_usage":                    {path: "/usage"},
	"search_cities":                {path: "/location/search", queryKeys: []string{"q", "limit", "offset"}},
	"get_natal_chart":              {method: http.MethodPost, path: "/astrology/natal-chart", queryKeys: []string{"lang"}},
	"get_synastry":                 {method: http.MethodPost, path: "/astrology/synastry", queryKeys: []string{"lang"}},
	"get_daily_horoscope":          {path: "/astrology/horoscope/{sign}/daily", pathKeys: []string{"sign"}, queryKeys: []string{"lang", "date", "timezone"}},
	"get_weekly_horoscope":         {path: "/astrology/horoscope/{sign}/weekly", pathKeys: []string{"sign"}, queryKeys: []string{"lang", "date", "timezone"}},
	"get_monthly_horoscope":        {path: "/astrology/horoscope/{sign}/monthly", pathKeys: []string{"sign"}, queryKeys: []string{"lang", "date", "timezone"}},
	"get_yearly_horoscope":         {path: "/astrology/horoscope/{sign}/yearly", pathKeys: []string{"sign"}, queryKeys: []string{"lang", "year", "timezone"}},
	"get_bazi_chart":               {method: http.MethodPost, path: "/chinese-astrology/bazi/chart", queryKeys: []string{"lang"}},
	"get_bazi_compatibility":       {method: http.MethodPost, path: "/chinese-astrology/bazi/compatibility", queryKeys: []string{"lang"}},
	"get_bodygraph":                {method: http.MethodPost, path: "/human-design/bodygraph", queryKeys: []string{"lang"}},
	"get_human_design_connection":  {method: http.MethodPost, path: "/human-design/connection", queryKeys: []string{"lang"}},
	"get_numerology_chart":         {method: http.MethodPost, path: "/numerology/chart", queryKeys: []string{"lang"}},
	"get_numerology_compatibility": {method: http.MethodPost, path: "/numerology/compatibility", queryKeys: []string{"lang"}},
	"list_tarot_cards":             {path: "/tarot/cards", queryKeys: []string{"lang", "limit", "offset", "arcana", "suit", "number"}},
	"get_tarot_card":               {path: "/tarot/cards/{id}", pathKeys: []string{"id"}, queryKeys: []string{"lang"}},
	"draw_tarot_cards":             {method: http.MethodPost, path: "/tarot/draw", queryKeys: []string{"lang"}},
	"get_daily_tarot":              {method: http.MethodPost, path: "/tarot/daily", queryKeys: []string{"lang"}},
	"cast_yes_no_tarot":            {method: http.MethodPost, path: "/tarot/yes-no", queryKeys: []string{"lang"}},
	"cast_three_card_tarot":        {method: http.MethodPost, path: "/tarot/spreads/three-card", queryKeys: []string{"lang"}},
	"cast_celtic_cross_tarot":      {method: http.MethodPost, path: "/tarot/spreads/celtic-cross", queryKeys: []string{"lang"}},
	"cast_love_tarot":              {method: http.MethodPost, path: "/tarot/spreads/love", queryKeys: []string{"lang"}},
	"cast_career_tarot":            {method: http.MethodPost, path: "/tarot/spreads/career", queryKeys: []string{"lang"}},
	"cast_custom_tarot":            {method: http.MethodPost, path: "/tarot/spreads/custom", queryKeys: []string{"lang"}},
	"cast_iching":                  {path: "/iching/cast", queryKeys: []string{"lang", "seed"}},
}

func (e *roxyapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "roxyapi.")
	route, ok := roxyapiRoutes[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "RoxyAPI", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(auth.HeaderValue, "pk_") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "RoxyAPI requires a server-side secret key (sk_), not a publishable browser key (pk_).")
	}
	input := map[string]any{}
	for key, value := range req.Input {
		input[key] = value
	}
	if sign, ok := input["sign"].(string); ok {
		input["sign"] = strings.ToLower(strings.TrimSpace(sign))
	}
	if activity, ok := input["activity"].(string); ok {
		input["activity"] = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(activity)), "_", "-")
	}
	start, _ := input["startDate"].(string)
	end, _ := input["endDate"].(string)
	if (name == "get_forecast_timeline" || name == "find_auspicious_days") && start != "" && end != "" && end < start {
		return nil, contract.Errorf(contract.ErrInvalidInput, "endDate must be on or after startDate.")
	}
	if name == "get_almanac_day" {
		date, _ := input["date"].(string)
		if date < "1900-01-01" || date > "2100-12-31" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "almanac date must be within years 1900 through 2100.")
		}
	}
	if name == "get_bazi_luck_pillars" || name == "get_bazi_day_master_strength" || name == "get_bazi_annual_forecast" {
		if hourClock, _ := input["hourClock"].(string); hourClock != "" && hourClock != "clock" {
			if _, ok := input["longitude"]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "longitude is required when hourClock is local-mean or solar.")
			}
		}
	}

	pathKeys := make(map[string]bool, len(route.pathKeys))
	for _, key := range route.pathKeys {
		pathKeys[key] = true
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		route.path = strings.Replace(route.path, "{"+key+"}", url.PathEscape(value), 1)
	}
	queryKeys := make(map[string]bool, len(route.queryKeys))
	query := url.Values{}
	for _, key := range route.queryKeys {
		queryKeys[key] = true
		if value, ok := input[key]; ok && value != nil && providers.ProviderStringValue(value) != "" {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     providers.ProviderURL(e.baseURL, route.path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if route.method == http.MethodPost {
		body := map[string]any{}
		for key, value := range input {
			if !pathKeys[key] && !queryKeys[key] && value != nil {
				body[key] = value
			}
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(roxyapiStatusError(raw, status), secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "RoxyAPI")
	if err != nil {
		return nil, err
	}
	return payload, nil
}

func roxyapiStatusError(raw []byte, status int) error {
	record, _ := providers.ProviderJSONValue(raw)
	object, _ := record.(map[string]any)
	upstreamCode, _ := object["code"].(string)
	message := providers.ProviderErrorMessage(record)
	if message == "" {
		message = "RoxyAPI request failed with HTTP " + strings.TrimSpace(string(raw))
	}
	if upstreamCode != "" {
		message = upstreamCode + ": " + message
	}
	return providers.ProviderStatusError(status, message)
}
