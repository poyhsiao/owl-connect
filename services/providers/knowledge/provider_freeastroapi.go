package knowledge

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const freeastroapiDefaultBaseURL = "https://api.freeastroapi.com"

type freeastroapiRoute struct {
	method string
	path   string
	output string
}

var freeastroapiRoutes = map[string]freeastroapiRoute{
	"freeastroapi.calculate_bazi":               {http.MethodPost, "/api/v1/chinese/bazi", "chart"},
	"freeastroapi.calculate_bazi_synastry":      {http.MethodPost, "/api/v1/chinese/bazi/synastry", "compatibility"},
	"freeastroapi.correct_bazi_time":            {http.MethodPost, "/api/v1/chinese/bazi/time-correction", "correction"},
	"freeastroapi.calculate_bazi_flow":          {http.MethodPost, "/api/v1/chinese/bazi/flow", "flow"},
	"freeastroapi.calculate_bazi_life_curve":    {http.MethodPost, "/api/v1/chinese/bazi/lifespan", "lifeCurve"},
	"freeastroapi.analyze_bazi_constitution":    {http.MethodPost, "/api/v1/chinese/bazi/health", "analysis"},
	"freeastroapi.get_chinese_calendar":         {http.MethodGet, "/api/v1/chinese/calendar", "calendar"},
	"freeastroapi.get_current_pillars":          {http.MethodGet, "/api/v1/chinese/today", "pillars"},
	"freeastroapi.get_bazi_dictionary":          {http.MethodGet, "/api/v1/chinese/bazi/dictionary", "dictionary"},
	"freeastroapi.search_cities":                {http.MethodGet, "/api/v2/geo/search", "cities"},
	"freeastroapi.get_moon_phase":               {http.MethodGet, "/api/v1/moon/phase", "moon"},
	"freeastroapi.get_moon_calendar":            {http.MethodGet, "/api/v1/moon/month", "calendar"},
	"freeastroapi.list_sky_events":              {http.MethodGet, "/api/v1/sky-events", "events"},
	"freeastroapi.calculate_ephemeris":          {http.MethodPost, "/api/v1/ephemeris/calculate", "ephemeris"},
	"freeastroapi.calculate_transit_timeline":   {http.MethodPost, "/api/v1/western/transits/timeline", "timeline"},
	"freeastroapi.calculate_vedic_chart":        {http.MethodPost, "/api/v2/vedic/calculate", "calculation"},
	"freeastroapi.calculate_numerology_profile": {http.MethodPost, "/api/v1/numerology/profile", "profile"},
}

var freeastroapiUpstreamFields = map[string]string{
	"latitude": "lat", "longitude": "lng", "timezone": "tz_str", "timeStandard": "time_standard",
	"language": "lang", "includeTenGods": "include_ten_gods", "includePinyin": "include_pinyin",
	"includeStars": "include_stars", "includeInteractions": "include_interactions",
	"includeProfessional": "include_professional", "includeDebug": "include_debug",
	"includeCurrentFlow": "include_current_flow", "personA": "person_a", "personB": "person_b",
	"targetYear": "target_year", "targetYearEnd": "target_year_end",
	"dictionaryResponse": "dictionary_response", "maxAge": "max_age",
	"cultivationFactor": "cultivation_factor", "includeTiming": "include_timing",
	"timingYearsAhead": "timing_years_ahead", "includeZodiac": "include_zodiac",
	"includeRiseSet": "include_rise_set", "includeVisuals": "include_visuals",
	"includeSpecial": "include_special", "includeEclipse": "include_eclipse",
	"includeForecast": "include_forecast", "includeInterpretation": "include_interpretation",
	"includeTraditionalMoon": "include_traditional_moon", "includeSignTimeline": "include_sign_timeline",
	"moonColor": "style_moon_color", "shadowColor": "style_shadow_color", "includeMoon": "include_moon",
	"includeExactHits": "include_exact_hits", "includeMoonExactHits": "include_moon_exact_hits",
	"includeIngresses": "include_ingresses", "includeRetrogrades": "include_retrogrades",
	"includeLunations": "include_lunations", "includeFormulation": "include_formulation",
	"tableStyle": "table_style", "zodiacType": "zodiac_type", "siderealAyanamsa": "sidereal_ayanamsa",
	"houseSystem": "house_system", "includeAspects": "include_aspects",
	"includeMinorAspects": "include_minor_aspects", "includeMoonVoidOfCourse": "include_moon_void_of_course",
	"includeFixedStars": "include_fixed_stars", "fixedStars": "fixed_stars", "includeHouses": "include_houses",
	"includeAngles": "include_angles", "timeKnown": "time_known", "rangeStart": "range_start",
	"rangeEnd": "range_end", "transitCategories": "transit_categories", "transitPlanets": "transit_planets",
	"natalPoints": "natal_points", "aspectTypes": "aspect_types", "orbSettings": "orb_settings",
	"byAspect": "by_aspect", "byCategory": "by_category", "byPlanet": "by_planet",
	"nodeType": "node_type", "includeAvastha": "include_avastha", "includeYogas": "include_yogas",
	"includePanchang": "include_panchang", "includeShadbala": "include_shadbala",
	"includeAshtakavarga": "include_ashtakavarga", "dashaLevels": "dasha_levels",
	"referenceDate": "reference_date", "masterPolicy": "master_policy", "compoundPolicy": "compound_policy",
	"nameSource": "name_source", "birthDate": "birth_date", "dateContext": "date_context",
	"yearAnchor": "year_anchor", "includeInterpretations": "include_interpretations",
}

type freeastroapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFreeastroapiExecutor() *freeastroapiExecutor {
	return &freeastroapiExecutor{client: http.DefaultClient, baseURL: freeastroapiDefaultBaseURL}
}

func (e *freeastroapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := freeastroapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "FreeAstroAPI", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "freeastroapi.search_cities" {
		input = freeastroapiCopyInput(input)
		if q, ok := input["query"].(string); ok {
			input["query"] = strings.TrimSpace(q)
		}
		if country, ok := input["country"].(string); ok {
			input["country"] = strings.ToUpper(strings.TrimSpace(country))
		}
	}
	if err := freeastroapiValidate(req.ActionID, route, input); err != nil {
		return nil, err
	}

	path := route.path
	query := map[string]string{}
	var body any
	if route.method == http.MethodPost {
		path, input = freeastroapiActionPath(req.ActionID, path, input)
		body = freeastroapiMapFields(input, freeastroapiUpstreamFields)
	} else {
		fieldMap := make(map[string]string, len(freeastroapiUpstreamFields)+3)
		for key, value := range freeastroapiUpstreamFields {
			fieldMap[key] = value
		}
		fieldMap["query"] = "q"
		switch req.ActionID {
		case "freeastroapi.get_moon_phase", "freeastroapi.get_moon_calendar":
			fieldMap["longitude"] = "lon"
		case "freeastroapi.list_sky_events":
			fieldMap["timezone"] = "timezone"
		}
		mapped := input
		if req.ActionID == "freeastroapi.get_chinese_calendar" {
			path += "/" + providers.JSEncode(providers.ProviderOptionalString(input, "date"))
			mapped = map[string]any{"language": input["language"]}
		}
		for key, value := range freeastroapiMapFields(mapped, fieldMap) {
			if value != nil {
				query[key] = providers.ProviderStringValue(value)
			}
		}
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if idempotency := providers.ProviderOptionalString(input, "idempotencyKey"); idempotency != "" {
		headers["Idempotency-Key"] = idempotency
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + freeastroapiEncodeQuery(query)
	}
	raw, status, callErr := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if callErr != nil {
		return nil, providers.ProviderRedactError(callErr, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := freeastroapiErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(freeastroapiStatusError(status, message), secret)
	}
	if parseErr != nil || payload == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "FreeAstroAPI response must be an object."), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "FreeAstroAPI response must be an object."), secret)
	}
	if req.ActionID == "freeastroapi.search_cities" {
		return freeastroapiNormalizeCities(record)
	}
	return map[string]any{route.output: record}, nil
}

func freeastroapiActionPath(action, path string, input map[string]any) (string, map[string]any) {
	if action == "freeastroapi.calculate_ephemeris" {
		start, okStart := input["start"].(string)
		end, okEnd := input["end"].(string)
		if (okStart && len(start) == 10) || (okEnd && len(end) == 10) {
			input = freeastroapiCopyInput(input)
			if okStart && len(start) == 10 {
				input["start"] = start + "T00:00:00"
			}
			if okEnd && len(end) == 10 {
				input["end"] = end + "T00:00:00"
			}
		}
	}
	return path, input
}

func freeastroapiCopyInput(input map[string]any) map[string]any {
	copied := make(map[string]any, len(input))
	for key, value := range input {
		copied[key] = value
	}
	return copied
}

func freeastroapiMapFields(input map[string]any, fieldMap map[string]string) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if key == "idempotencyKey" {
			continue
		}
		name := key
		if mapped, ok := fieldMap[key]; ok {
			name = mapped
		}
		if nested, ok := value.(map[string]any); ok {
			out[name] = freeastroapiMapFields(nested, fieldMap)
			continue
		}
		out[name] = value
	}
	return out
}

func freeastroapiEncodeQuery(query map[string]string) string {
	values := make([]string, 0, len(query))
	for key, value := range query {
		values = append(values, providers.JSEncode(key)+"="+providers.JSEncode(value))
	}
	return strings.Join(values, "&")
}

func freeastroapiValidate(action string, route freeastroapiRoute, input map[string]any) error {
	switch action {
	case "freeastroapi.search_cities":
		q := strings.TrimSpace(providers.ProviderOptionalString(input, "query"))
		if len([]rune(q)) < 2 || len([]rune(q)) > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "query must contain 2-100 characters after trimming.")
		}
	case "freeastroapi.calculate_bazi_flow":
		start, hasStart, err := providers.ProviderOptionalInt(input, "targetYear")
		if err != nil {
			return err
		}
		end, hasEnd, err := providers.ProviderOptionalInt(input, "targetYearEnd")
		if err != nil {
			return err
		}
		if hasStart && hasEnd && input["targetYearEnd"] != nil && end != start {
			return contract.Errorf(contract.ErrInvalidInput, "targetYearEnd must equal targetYear; each request supports one prediction year.")
		}
	}
	if action == "freeastroapi.calculate_bazi_synastry" {
		for _, key := range []string{"personA", "personB"} {
			person, ok := input[key].(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
			}
			if err := freeastroapiCalendarDate(person); err != nil {
				return err
			}
		}
	} else if strings.HasPrefix(route.path, "/api/v1/chinese/") && route.method == http.MethodPost {
		if err := freeastroapiCalendarDate(input); err != nil {
			return err
		}
	}
	return nil
}

func freeastroapiCalendarDate(input map[string]any) error {
	year, hasYear, err := providers.ProviderOptionalInt(input, "year")
	if err != nil || !hasYear || year < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "year must be a positive integer.")
	}
	month, hasMonth, err := providers.ProviderOptionalInt(input, "month")
	if err != nil || !hasMonth || month < 1 || month > 12 {
		return contract.Errorf(contract.ErrInvalidInput, "month must be between 1 and 12.")
	}
	leap := year%4 == 0 && (input["calendar"] == "julian" || year%100 != 0 || year%400 == 0)
	days := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if leap {
		days[1] = 29
	}
	day, hasDay, err := providers.ProviderOptionalInt(input, "day")
	if err != nil || !hasDay || day < 1 || day > days[month-1] {
		return contract.Errorf(contract.ErrInvalidInput, "The supplied calendar date does not exist.")
	}
	return nil
}

func freeastroapiNormalizeCities(payload map[string]any) (any, error) {
	results, ok := payload["results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "FreeAstroAPI city results must be an array.")
	}
	cities := make([]any, 0, len(results))
	for _, item := range results {
		city, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FreeAstroAPI city must be an object.")
		}
		lat, okLat, _ := providers.ProviderOptionalNumber(city, "lat")
		lng, okLng, _ := providers.ProviderOptionalNumber(city, "lng")
		if !okLat || !okLng {
			return nil, contract.Errorf(contract.ErrProviderRequest, "FreeAstroAPI city is missing coordinates.")
		}
		cities = append(cities, map[string]any{
			"name":       providers.ProviderOptionalString(city, "name"),
			"country":    providers.ProviderOptionalString(city, "country"),
			"state":      providers.ProviderNullableString(city["state"]),
			"district":   providers.ProviderNullableString(city["district"]),
			"latitude":   lat,
			"longitude":  lng,
			"timezone":   providers.ProviderNullableString(city["timezone"]),
			"population": providers.ProviderNullableNumber(city["population"]),
			"raw":        city,
		})
	}
	return map[string]any{"cities": cities, "count": len(cities), "raw": payload}, nil
}

func freeastroapiErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return fmt.Sprintf("FreeAstroAPI request failed with status %d", status)
	}
	detail := ""
	if value, ok := record["detail"].(string); ok {
		detail = value
	} else if items, ok := record["detail"].([]any); ok {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				if msg, ok := entry["msg"].(string); ok && msg != "" {
					parts = append(parts, msg)
				}
			}
		}
		detail = strings.Join(parts, "; ")
	}
	if detail == "" {
		detail = providers.ProviderOptionalString(record, "message")
	}
	if detail == "" {
		detail = providers.ProviderOptionalString(record, "error")
	}
	if detail == "" {
		detail = fmt.Sprintf("FreeAstroAPI request failed with status %d", status)
	}
	if code := providers.ProviderOptionalString(record, "code"); code != "" {
		return detail + " (" + code + ")"
	}
	return detail
}

func freeastroapiStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return &contract.RuntimeError{Code: "authorization_failed", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
