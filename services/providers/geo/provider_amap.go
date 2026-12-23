package geo

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const amapAPIBaseURL = "https://restapi.amap.com"

const amapMaxGetURLLength = 2000

var amapAuthErrorInfos = map[string]struct{}{
	"INVALID_USER_KEY":       {},
	"SERVICE_NOT_AVAILABLE":  {},
	"USERKEY_PLAT_NOMATCH":   {},
	"INVALID_USER_DOMAIN":    {},
	"INVALID_USER_IP":        {},
	"INVALID_USER_SIGNATURE": {},
	"INVALID_USER_SCODE":     {},
}

var amapAuthErrorInfocodes = map[string]struct{}{"10001": {}, "10002": {}}

var amapRateLimitInfos = map[string]struct{}{
	"DAILY_QUERY_OVER_LIMIT": {},
	"ACCESS_TOO_FREQUENT":    {},
}

var amapRateLimitInfocodes = map[string]struct{}{"10003": {}, "10004": {}}

var amapInputErrorInfos = map[string]struct{}{
	"MISSING_REQUIRED_PARAMS": {},
	"INVALID_PARAMS":          {},
}

var amapInputErrorInfocodes = map[string]struct{}{"18001": {}, "18002": {}}

// amapExecutor implements the AMap geocoding, place search, district, weather
// and route planning actions.
type amapExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmapExecutor() *amapExecutor {
	return &amapExecutor{client: http.DefaultClient, baseURL: amapAPIBaseURL}
}

func (e *amapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AMap", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "amap.geocode":
		return e.geocode(ctx, req.Input, auth, secret)
	case "amap.reverse_geocode":
		return e.reverseGeocode(ctx, req.Input, auth, secret)
	case "amap.search_places":
		return e.searchPlaces(ctx, req.Input, auth, secret)
	case "amap.search_places_around":
		return e.searchPlacesAround(ctx, req.Input, auth, secret)
	case "amap.search_places_polygon":
		return e.searchPlacesPolygon(ctx, req.Input, auth, secret)
	case "amap.get_place_detail":
		return e.getPlaceDetail(ctx, req.Input, auth, secret)
	case "amap.input_tips":
		return e.inputTips(ctx, req.Input, auth, secret)
	case "amap.ip_locate":
		return e.ipLocate(ctx, req.Input, auth, secret)
	case "amap.district_search":
		return e.districtSearch(ctx, req.Input, auth, secret)
	case "amap.weather":
		return e.weather(ctx, req.Input, auth, secret)
	case "amap.route_driving":
		return e.routeDriving(ctx, req.Input, auth, secret)
	case "amap.route_walking":
		return e.routeWalking(ctx, req.Input, auth, secret)
	case "amap.route_bicycling":
		return e.routeBicycling(ctx, req.Input, auth, secret)
	case "amap.route_electrobike":
		return e.routeElectrobike(ctx, req.Input, auth, secret)
	case "amap.route_transit":
		return e.routeTransit(ctx, req.Input, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func amapQuery(auth providers.APIKeyAuth) url.Values {
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)

	return query
}

func (e *amapExecutor) get(ctx context.Context, path string, query url.Values, secret string) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "AMap request failed.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "AMap returned a non-object JSON response.")
	}
	if statusText, _ := record["status"].(string); statusText != "1" {
		return nil, amapRequestError(status, record, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "AMap request failed.")
	}

	return record, nil
}

// amapRequestError maps the provider's info/infocode fields onto the runtime
// error codes: rate limits, credential/authorization failures and bad input.
func amapRequestError(status int, payload map[string]any, secret string) error {
	info, _ := payload["info"].(string)
	infocode, _ := payload["infocode"].(string)
	message := providers.ProviderRedactKey(amapErrorMessage(status, info, infocode), secret)

	_, authInfo := amapAuthErrorInfos[info]
	_, authCode := amapAuthErrorInfocodes[infocode]
	_, rateInfo := amapRateLimitInfos[info]
	_, rateCode := amapRateLimitInfocodes[infocode]
	_, inputInfo := amapInputErrorInfos[info]
	_, inputCode := amapInputErrorInfocodes[infocode]

	switch {
	case status == http.StatusTooManyRequests || rateInfo || rateCode:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden || authInfo || authCode:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusBadRequest || inputInfo || inputCode:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func amapErrorMessage(status int, info, infocode string) string {
	switch {
	case info != "" && infocode != "":
		return info + " (" + infocode + ")"
	case info != "":
		return info
	case infocode != "":
		return "amap request failed with " + infocode
	default:
		return "amap request failed with " + strconv.Itoa(status)
	}
}

func (e *amapExecutor) geocode(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	address, err := providers.ProviderInputString(input, "address")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("address", address)
	if city := strings.TrimSpace(providers.ProviderOptionalString(input, "city")); city != "" {
		query.Set("city", city)
	}

	payload, err := e.get(ctx, "/v3/geocode/geo", query, secret)
	if err != nil {
		return nil, err
	}

	geocodes := amapObjectArray(payload["geocodes"])
	normalized := make([]any, 0, len(geocodes))
	for _, item := range geocodes {
		normalized = append(normalized, amapCompact(map[string]any{
			"formattedAddress": amapOptionalString(item["formatted_address"]),
			"country":          amapOptionalString(item["country"]),
			"province":         amapOptionalString(item["province"]),
			"city":             amapStringOrStringArray(item["city"]),
			"district":         amapOptionalString(item["district"]),
			"adcode":           amapOptionalString(item["adcode"]),
			"location":         amapOptionalString(item["location"]),
		}))
	}

	return map[string]any{"geocodes": normalized}, nil
}

func (e *amapExecutor) reverseGeocode(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	location, err := providers.ProviderInputString(input, "location")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("location", location)
	if radius, ok, err := providers.ProviderOptionalInt(input, "radius"); err != nil {
		return nil, err
	} else if ok {
		query.Set("radius", strconv.Itoa(radius))
	}
	if extensions := strings.TrimSpace(providers.ProviderOptionalString(input, "extensions")); extensions != "" {
		query.Set("extensions", extensions)
	}
	if roadLevel, ok, err := providers.ProviderOptionalInt(input, "roadLevel"); err != nil {
		return nil, err
	} else if ok {
		query.Set("roadlevel", strconv.Itoa(roadLevel))
	}

	payload, err := e.get(ctx, "/v3/geocode/regeo", query, secret)
	if err != nil {
		return nil, err
	}
	regeocode := amapObject(payload["regeocode"])

	return amapCompact(map[string]any{
		"formattedAddress": amapOptionalString(regeocode["formatted_address"]),
		"addressComponent": amapOptionalObject(regeocode["addressComponent"]),
		"pois":             amapObjectArray(regeocode["pois"]),
		"roads":            amapObjectArray(regeocode["roads"]),
		"roadinters":       amapObjectArray(regeocode["roadinters"]),
		"aois":             amapObjectArray(regeocode["aois"]),
	}), nil
}

func (e *amapExecutor) searchPlaces(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	keywords, err := providers.ProviderInputString(input, "keywords")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("keywords", keywords)
	if region := strings.TrimSpace(providers.ProviderOptionalString(input, "region")); region != "" {
		query.Set("region", region)
	}
	if cityLimit, ok := input["cityLimit"].(bool); ok {
		query.Set("city_limit", strconv.FormatBool(cityLimit))
	}
	if types := strings.TrimSpace(providers.ProviderOptionalString(input, "types")); types != "" {
		query.Set("types", types)
	}
	if pageNum, ok, err := providers.ProviderOptionalInt(input, "pageNum"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_num", strconv.Itoa(pageNum))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}

	payload, err := e.get(ctx, "/v5/place/text", query, secret)
	if err != nil {
		return nil, err
	}

	return amapPoiSearchOutput(payload), nil
}

func (e *amapExecutor) searchPlacesAround(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	location, err := providers.ProviderInputString(input, "location")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("location", location)
	if radius, ok, err := providers.ProviderOptionalInt(input, "radius"); err != nil {
		return nil, err
	} else if ok {
		query.Set("radius", strconv.Itoa(radius))
	}
	if keywords := strings.TrimSpace(providers.ProviderOptionalString(input, "keywords")); keywords != "" {
		query.Set("keywords", keywords)
	}
	if types := strings.TrimSpace(providers.ProviderOptionalString(input, "types")); types != "" {
		query.Set("types", types)
	}
	if sortRule := strings.TrimSpace(providers.ProviderOptionalString(input, "sortRule")); sortRule != "" {
		query.Set("sortrule", sortRule)
	}
	if pageNum, ok, err := providers.ProviderOptionalInt(input, "pageNum"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_num", strconv.Itoa(pageNum))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}

	payload, err := e.get(ctx, "/v5/place/around", query, secret)
	if err != nil {
		return nil, err
	}

	return amapPoiSearchOutput(payload), nil
}

func (e *amapExecutor) searchPlacesPolygon(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	polygon, err := providers.ProviderInputString(input, "polygon")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("polygon", polygon)
	if keywords := strings.TrimSpace(providers.ProviderOptionalString(input, "keywords")); keywords != "" {
		query.Set("keywords", keywords)
	}
	if types := strings.TrimSpace(providers.ProviderOptionalString(input, "types")); types != "" {
		query.Set("types", types)
	}
	if pageNum, ok, err := providers.ProviderOptionalInt(input, "pageNum"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_num", strconv.Itoa(pageNum))
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page_size", strconv.Itoa(pageSize))
	}
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}

	payload, err := e.get(ctx, "/v5/place/polygon", query, secret)
	if err != nil {
		return nil, err
	}

	return amapPoiSearchOutput(payload), nil
}

func (e *amapExecutor) getPlaceDetail(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("id", id)
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}

	payload, err := e.get(ctx, "/v5/place/detail", query, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"pois": amapPoiArray(payload["pois"])}, nil
}

func (e *amapExecutor) inputTips(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	keywords, err := providers.ProviderInputString(input, "keywords")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("keywords", keywords)
	if tipType := strings.TrimSpace(providers.ProviderOptionalString(input, "type")); tipType != "" {
		query.Set("type", tipType)
	}
	if location := strings.TrimSpace(providers.ProviderOptionalString(input, "location")); location != "" {
		query.Set("location", location)
	}
	if city := strings.TrimSpace(providers.ProviderOptionalString(input, "city")); city != "" {
		query.Set("city", city)
	}
	if cityLimit, ok := input["cityLimit"].(bool); ok {
		query.Set("citylimit", strconv.FormatBool(cityLimit))
	}
	if dataType := strings.TrimSpace(providers.ProviderOptionalString(input, "dataType")); dataType != "" {
		query.Set("datatype", dataType)
	}

	payload, err := e.get(ctx, "/v3/assistant/inputtips", query, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"tips": amapObjectArray(payload["tips"])}, nil
}

func (e *amapExecutor) ipLocate(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	ip := strings.TrimSpace(providers.ProviderOptionalString(input, "ip"))
	if ip == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ip is required.")
	}
	query := amapQuery(auth)
	query.Set("ip", ip)

	payload, err := e.get(ctx, "/v3/ip", query, secret)
	if err != nil {
		return nil, err
	}

	return amapCompact(map[string]any{
		"province":  amapOptionalString(payload["province"]),
		"city":      amapOptionalString(payload["city"]),
		"adcode":    amapOptionalString(payload["adcode"]),
		"rectangle": amapOptionalString(payload["rectangle"]),
	}), nil
}

func (e *amapExecutor) districtSearch(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	keywords, err := providers.ProviderInputString(input, "keywords")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("keywords", keywords)
	if subDistrict, ok, err := providers.ProviderOptionalInt(input, "subDistrict"); err != nil {
		return nil, err
	} else if ok {
		query.Set("subdistrict", strconv.Itoa(subDistrict))
	}
	if extensions := strings.TrimSpace(providers.ProviderOptionalString(input, "extensions")); extensions != "" {
		query.Set("extensions", extensions)
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		query.Set("offset", strconv.Itoa(offset))
	}
	if filter := strings.TrimSpace(providers.ProviderOptionalString(input, "filter")); filter != "" {
		query.Set("filter", filter)
	}

	payload, err := e.get(ctx, "/v3/config/district", query, secret)
	if err != nil {
		return nil, err
	}

	return amapCompact(map[string]any{
		"count":     amapOptionalString(payload["count"]),
		"districts": amapObjectArray(payload["districts"]),
	}), nil
}

func (e *amapExecutor) weather(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	city, err := providers.ProviderInputString(input, "city")
	if err != nil {
		return nil, err
	}
	extensions := strings.TrimSpace(providers.ProviderOptionalString(input, "extensions"))
	query := amapQuery(auth)
	query.Set("city", city)
	if extensions != "" {
		query.Set("extensions", extensions)
	}

	payload, err := e.get(ctx, "/v3/weather/weatherInfo", query, secret)
	if err != nil {
		return nil, err
	}
	if extensions == "all" {
		return map[string]any{"forecasts": amapObjectArray(payload["forecasts"])}, nil
	}

	return map[string]any{"lives": amapObjectArray(payload["lives"])}, nil
}

func (e *amapExecutor) routeWalking(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	return e.simpleRoute(ctx, "/v5/direction/walking", input, auth, secret, nil)
}

func (e *amapExecutor) routeBicycling(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	return e.simpleRoute(ctx, "/v5/direction/bicycling", input, auth, secret, func(query url.Values) {
		if alternativeRoute := strings.TrimSpace(providers.ProviderOptionalString(input, "alternativeRoute")); alternativeRoute != "" {
			query.Set("alternative_route", alternativeRoute)
		}
	})
}

func (e *amapExecutor) routeElectrobike(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	return e.simpleRoute(ctx, "/v5/direction/electrobike", input, auth, secret, nil)
}

func (e *amapExecutor) simpleRoute(ctx context.Context, path string, input map[string]any, auth providers.APIKeyAuth, secret string, setExtra func(url.Values)) (any, error) {
	origin, err := providers.ProviderInputString(input, "origin")
	if err != nil {
		return nil, err
	}
	destination, err := providers.ProviderInputString(input, "destination")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("origin", origin)
	query.Set("destination", destination)
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}
	if setExtra != nil {
		setExtra(query)
	}
	if err := amapAssertURLLength(e.baseURL, path, query); err != nil {
		return nil, err
	}

	payload, err := e.get(ctx, path, query, secret)
	if err != nil {
		return nil, err
	}
	route := amapObject(payload["route"])

	return map[string]any{
		"route": amapCompact(map[string]any{
			"origin":      amapOptionalString(route["origin"]),
			"destination": amapOptionalString(route["destination"]),
			"paths":       amapSimpleRoutePaths(route["paths"], amapHasShowField(input["showFields"], "cost")),
		}),
	}, nil
}

func (e *amapExecutor) routeDriving(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	origin, err := providers.ProviderInputString(input, "origin")
	if err != nil {
		return nil, err
	}
	destination, err := providers.ProviderInputString(input, "destination")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("origin", origin)
	query.Set("destination", destination)
	for name, key := range map[string]string{
		"waypoints":     "waypoints",
		"strategy":      "strategy",
		"plate":         "plate",
		"carType":       "cartype",
		"avoidPolygons": "avoidpolygons",
		"showFields":    "show_fields",
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			query.Set(key, value)
		}
	}
	if err := amapAssertURLLength(e.baseURL, "/v5/direction/driving", query); err != nil {
		return nil, err
	}

	payload, err := e.get(ctx, "/v5/direction/driving", query, secret)
	if err != nil {
		return nil, err
	}
	route := amapObject(payload["route"])

	return map[string]any{
		"route": amapCompact(map[string]any{
			"origin":      amapOptionalString(route["origin"]),
			"destination": amapOptionalString(route["destination"]),
			"taxi_cost":   amapOptionalString(route["taxi_cost"]),
			"paths":       amapDrivingRoutePaths(route["paths"], amapHasShowField(input["showFields"], "cost")),
		}),
	}, nil
}

func (e *amapExecutor) routeTransit(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	origin, err := providers.ProviderInputString(input, "origin")
	if err != nil {
		return nil, err
	}
	destination, err := providers.ProviderInputString(input, "destination")
	if err != nil {
		return nil, err
	}
	originCity, err := providers.ProviderInputString(input, "originCity")
	if err != nil {
		return nil, err
	}
	destinationCity, err := providers.ProviderInputString(input, "destinationCity")
	if err != nil {
		return nil, err
	}
	query := amapQuery(auth)
	query.Set("origin", origin)
	query.Set("destination", destination)
	query.Set("city1", originCity)
	query.Set("city2", destinationCity)
	if strategy := strings.TrimSpace(providers.ProviderOptionalString(input, "strategy")); strategy != "" {
		query.Set("strategy", strategy)
	}
	if nightFlag := strings.TrimSpace(providers.ProviderOptionalString(input, "nightFlag")); nightFlag != "" {
		query.Set("nightflag", nightFlag)
	}
	if showFields := strings.TrimSpace(providers.ProviderOptionalString(input, "showFields")); showFields != "" {
		query.Set("show_fields", showFields)
	}
	if err := amapAssertURLLength(e.baseURL, "/v5/direction/transit/integrated", query); err != nil {
		return nil, err
	}

	payload, err := e.get(ctx, "/v5/direction/transit/integrated", query, secret)
	if err != nil {
		return nil, err
	}
	route := amapObject(payload["route"])
	includeCost := amapHasShowField(input["showFields"], "cost")

	return map[string]any{
		"route": amapCompact(map[string]any{
			"origin":      amapOptionalString(route["origin"]),
			"destination": amapOptionalString(route["destination"]),
			"cost":        amapTransitTaxiCost(route["cost"], includeCost),
			"transits":    amapTransitRoutes(route["transits"], includeCost),
		}),
	}, nil
}

func amapPoiSearchOutput(payload map[string]any) map[string]any {
	return amapCompact(map[string]any{
		"count": amapOptionalString(payload["count"]),
		"pois":  amapPoiArray(payload["pois"]),
	})
}

func amapPoiArray(value any) []any {
	items := amapObjectArray(value)
	pois := make([]any, 0, len(items))
	for _, item := range items {
		pois = append(pois, amapCompact(map[string]any{
			"id":       amapOptionalString(item["id"]),
			"name":     amapOptionalString(item["name"]),
			"type":     amapOptionalString(item["type"]),
			"typecode": amapOptionalString(item["typecode"]),
			"address":  amapOptionalString(item["address"]),
			"location": amapOptionalString(item["location"]),
			"pname":    amapOptionalString(item["pname"]),
			"cityname": amapOptionalString(item["cityname"]),
			"adname":   amapOptionalString(item["adname"]),
		}))
	}

	return pois
}

func amapSimpleRoutePaths(value any, includeCost bool) []any {
	items := amapObjectArray(value)
	paths := make([]any, 0, len(items))
	for _, item := range items {
		normalized := map[string]any{
			"distance": amapOptionalString(item["distance"]),
			"steps":    amapObjectArray(item["steps"]),
		}
		if cost := amapObject(item["cost"]); includeCost && cost != nil {
			normalized["cost"] = amapCompact(map[string]any{"duration": amapOptionalString(cost["duration"])})
		}
		paths = append(paths, amapCompact(normalized))
	}

	return paths
}

func amapDrivingRoutePaths(value any, includeCost bool) []any {
	items := amapObjectArray(value)
	paths := make([]any, 0, len(items))
	for _, item := range items {
		normalized := map[string]any{
			"distance":    amapOptionalString(item["distance"]),
			"restriction": amapOptionalString(item["restriction"]),
			"steps":       amapObjectArray(item["steps"]),
		}
		if cost := amapObject(item["cost"]); includeCost && cost != nil {
			normalized["cost"] = amapCompact(map[string]any{
				"duration": amapOptionalString(cost["duration"]),
				"tolls":    amapOptionalString(cost["tolls"]),
			})
		}
		paths = append(paths, amapCompact(normalized))
	}

	return paths
}

func amapTransitRoutes(value any, includeCost bool) []any {
	items := amapObjectArray(value)
	transits := make([]any, 0, len(items))
	for _, item := range items {
		normalized := map[string]any{
			"distance":  amapOptionalString(item["distance"]),
			"nightflag": amapOptionalString(item["nightflag"]),
			"segments":  amapTransitSegments(item["segments"], includeCost),
		}
		if cost := amapObject(item["cost"]); includeCost && cost != nil {
			normalized["cost"] = amapCompact(map[string]any{"duration": amapOptionalString(cost["duration"])})
		}
		transits = append(transits, amapCompact(normalized))
	}

	return transits
}

func amapTransitSegments(value any, includeCost bool) []any {
	items := amapObjectArray(value)
	segments := make([]any, 0, len(items))
	for _, item := range items {
		if !includeCost {
			segment := make(map[string]any, len(item))
			for key, value := range item {
				if key == "cost" {
					continue
				}
				segment[key] = value
			}
			segments = append(segments, segment)
			continue
		}
		if cost := amapObject(item["cost"]); cost != nil {
			segment := make(map[string]any, len(item))
			for key, value := range item {
				segment[key] = value
			}
			segment["cost"] = amapCompact(map[string]any{"transit_fee": amapOptionalString(cost["transit_fee"])})
			segments = append(segments, segment)
			continue
		}
		segments = append(segments, item)
	}

	return segments
}

func amapTransitTaxiCost(value any, includeCost bool) any {
	if !includeCost {
		return nil
	}
	cost := amapObject(value)
	if cost == nil {
		return nil
	}

	return amapCompact(map[string]any{"taxi_fee": amapOptionalString(cost["taxi_fee"])})
}

func amapAssertURLLength(baseURL, path string, query url.Values) error {
	if len(strings.TrimRight(baseURL, "/")+path+"?"+query.Encode()) > amapMaxGetURLLength {
		return contract.Errorf(contract.ErrInvalidInput, "amap GET request is too long.")
	}

	return nil
}

func amapHasShowField(value any, expected string) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	for _, field := range strings.Split(text, ",") {
		if strings.TrimSpace(field) == expected {
			return true
		}
	}

	return false
}

func amapCompact(fields map[string]any) map[string]any {
	for key, value := range fields {
		if value == nil {
			delete(fields, key)
		}
	}

	return fields
}

func amapOptionalString(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return text
}

func amapStringOrStringArray(value any) any {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}

		return values
	default:
		return nil
	}
}

func amapObject(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

func amapOptionalObject(value any) any {
	if object := amapObject(value); object != nil {
		return object
	}

	return nil
}

func amapObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	objects := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object := amapObject(item); object != nil {
			objects = append(objects, object)
		}
	}

	return objects
}
