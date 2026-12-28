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

const tencentMapsBaseURL = "https://apis.map.qq.com"

type tencentMapsRoute struct {
	method   string
	path     string
	required []string
	query    map[string]string
}

var tencentMapsRoutes = map[string]tencentMapsRoute{
	"geocode": {http.MethodGet, "/ws/geocoder/v1", []string{"address"}, map[string]string{
		"address": "address", "policy": "policy",
	}},
	"reverse_geocode": {http.MethodGet, "/ws/geocoder/v1", []string{"location"}, map[string]string{
		"location": "location", "radius": "radius", "getPoi": "get_poi", "poiOptions": "poi_options",
	}},
	"search_places": {http.MethodGet, "/ws/place/v1/search", []string{"keywords", "region"}, map[string]string{
		"keywords": "keyword", "getSubPois": "get_subpois", "filter": "filter", "addedFields": "added_fields",
		"pageIndex": "page_index", "pageSize": "page_size",
	}},
	"search_places_around": {http.MethodGet, "/ws/place/v1/search", []string{"keywords", "location"}, map[string]string{
		"keywords": "keyword", "getSubPois": "get_subpois", "filter": "filter", "addedFields": "added_fields",
		"orderBy": "orderby", "pageIndex": "page_index", "pageSize": "page_size",
	}},
	"search_places_polygon": {http.MethodGet, "/ws/place/v1/search_by_polygon", []string{"polygon", "keywords"}, map[string]string{
		"polygon": "polygon", "keywords": "keyword", "filter": "filter", "addedFields": "added_fields",
		"pageIndex": "page_index", "pageSize": "page_size",
	}},
	"get_place_detail": {http.MethodGet, "/ws/place/v1/detail", []string{"id"}, map[string]string{
		"id": "id", "getSubPois": "get_subpois", "addedFields": "added_fields",
	}},
	"input_tips": {http.MethodGet, "/ws/place/v1/suggestion", []string{"keywords"}, map[string]string{
		"keywords": "keyword", "region": "region", "regionFix": "region_fix", "location": "location",
		"getSubPois": "get_subpois", "getAd": "get_ad", "policy": "policy", "filter": "filter",
		"addedFields": "added_fields", "addressFormat": "address_format",
	}},
	"ip_locate": {http.MethodGet, "/ws/location/v1/ip", nil, map[string]string{"ip": "ip"}},
	"district_search": {http.MethodGet, "/ws/district/v1/list", []string{"mode"}, map[string]string{
		"structType": "struct_type", "id": "id", "keyword": "keyword", "getPolygon": "get_polygon", "maxOffset": "max_offset",
	}},
	"weather": {http.MethodGet, "/ws/weather/v1", nil, map[string]string{
		"adcode": "adcode", "location": "location", "type": "type", "getMd": "get_md", "addedFields": "added_fields",
	}},
	"route_driving": {http.MethodGet, "/ws/direction/v1/driving", []string{"from", "to"}, map[string]string{
		"from": "from", "fromPoi": "from_poi", "to": "to", "toPoi": "to_poi", "toPoiName": "to_poiname",
		"waypoints": "waypoints", "waypointOrder": "waypoint_order", "withDest": "with_dest",
		"departureTime": "departure_time", "plateNumber": "plate_number", "carType": "cartype", "policy": "policy",
		"avoidPolygons": "avoid_polygons", "getMultipleRoutes": "get_mp", "getSpeed": "get_speed",
		"addedFields": "added_fields", "noStep": "no_step", "serviceLevel": "service_level",
	}},
	"route_walking": {http.MethodGet, "/ws/direction/v1/walking", []string{"from", "to"}, map[string]string{
		"from": "from", "to": "to", "toPoi": "to_poi",
	}},
	"route_bicycling": {http.MethodGet, "/ws/direction/v1/bicycling", []string{"from", "to"}, map[string]string{
		"from": "from", "to": "to", "toPoi": "to_poi", "addedFields": "added_fields",
	}},
	"route_transit": {http.MethodGet, "/ws/direction/v1/transit", []string{"from", "to"}, map[string]string{
		"from": "from", "fromPoi": "from_poi", "to": "to", "toPoi": "to_poi",
		"departureTime": "departure_time", "policy": "policy", "addedFields": "added_fields",
	}},
	"distance_matrix": {http.MethodPost, "/ws/distance/v1/matrix", []string{"mode", "from", "to"}, map[string]string{
		"mode": "mode", "from": "from", "to": "to",
	}},
}

type tencentMapsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTencentMapsExecutor() *tencentMapsExecutor {
	return &tencentMapsExecutor{client: http.DefaultClient, baseURL: tencentMapsBaseURL}
}

func (e *tencentMapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tencent Maps", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "tencent_maps.")
	route, ok := tencentMapsRoutes[action]
	if !ok || req.ActionID != "tencent_maps."+action {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, key := range route.required {
		if _, err := providers.ProviderInputString(input, key); err != nil {
			return nil, err
		}
	}

	path := route.path
	if action == "district_search" {
		switch providers.ProviderOptionalString(input, "mode") {
		case "list":
			path = "/ws/district/v1/list"
		case "children":
			path = "/ws/district/v1/getchildren"
		case "search":
			path = "/ws/district/v1/search"
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported district search mode: %s", providers.ProviderOptionalString(input, "mode"))
		}
	}
	if action == "distance_matrix" {
		if err := tencentMapsCoordinateLimits(providers.ProviderOptionalString(input, "from"), providers.ProviderOptionalString(input, "to")); err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	query.Set("key", secret)
	for src, dst := range route.query {
		if value, ok := input[src]; ok && value != nil {
			query.Set(dst, providers.ProviderQueryString(value))
		}
	}
	var extra map[string]string
	switch action {
	case "search_places":
		autoExtend, hasAutoExtend, err := providers.ProviderOptionalInt(input, "autoExtend")
		if err != nil {
			return nil, err
		}
		var extend *int
		if hasAutoExtend {
			extend = &autoExtend
		}
		extra = map[string]string{"boundary": tencentMapsRegionBoundary(providers.ProviderOptionalString(input, "region"), extend, providers.ProviderOptionalString(input, "locationBias"))}
	case "search_places_around":
		radius, ok, err := providers.ProviderOptionalInt(input, "radius")
		if err != nil {
			return nil, err
		}
		if !ok {
			radius = 1000
		}
		autoExtend, hasAutoExtend, err := providers.OptionalBool(input, "autoExtend")
		if err != nil {
			return nil, err
		}
		extra = map[string]string{"boundary": tencentMapsNearbyBoundary(providers.ProviderOptionalString(input, "location"), radius, autoExtend, hasAutoExtend)}
	}
	for key, value := range extra {
		query.Set(key, value)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	var body any
	if route.method == http.MethodPost {
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		body = map[string]any{"key": secret, "from": input["from"], "to": input["to"]}
	} else {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Tencent Maps returned a non-JSON response."), secret)
	}
	code, _, _ := providers.ProviderOptionalInt(record, "status")
	if status < 200 || status >= 300 || code != 0 {
		return nil, providers.ProviderRedactError(tencentMapsStatusError(status, code, providers.ProviderOptionalString(record, "message"), secret), secret)
	}
	return tencentMapsNormalize(action, record), nil
}

func tencentMapsStatusError(status, code int, message, secret string) error {
	if message == "" {
		message = "Tencent Maps request failed"
	}
	message = providers.ProviderRedactKey(message, secret)
	switch code {
	case 120, 121:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case 300, 301, 306, 310, 311, 320, 330:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case 110, 111, 112, 113, 190, 199:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func tencentMapsNormalize(action string, record map[string]any) any {
	result, _ := record["result"].(map[string]any)
	switch action {
	case "geocode":
		geocodes := []any{}
		if result != nil {
			components, _ := result["address_components"].(map[string]any)
			adInfo, _ := result["ad_info"].(map[string]any)
			geocodes = append(geocodes, map[string]any{
				"title": result["title"], "location": tencentMapsLocation(result["location"]),
				"province": components["province"], "city": components["city"], "district": components["district"],
				"street": components["street"], "streetNumber": components["street_number"],
				"adcode": adInfo["adcode"], "adLevel": result["level"],
			})
		}
		return map[string]any{"geocodes": geocodes}
	case "reverse_geocode":
		pois := []any{}
		if result != nil {
			if items, ok := result["pois"].([]any); ok {
				for _, item := range items {
					pois = append(pois, tencentMapsPOI(item))
				}
			}
		}
		out := map[string]any{"pois": pois}
		if result != nil {
			out["formattedAddress"] = result["address"]
			out["formattedAddresses"] = result["formatted_addresses"]
			out["addressComponent"] = result["address_component"]
			out["adInfo"] = result["ad_info"]
		}
		return out
	case "search_places", "search_places_around", "search_places_polygon":
		return map[string]any{
			"count": record["count"], "pois": tencentMapsPOIs(record["data"]), "clusters": record["cluster"],
		}
	case "get_place_detail":
		return map[string]any{"pois": tencentMapsPOIs(result)}
	case "input_tips":
		return map[string]any{"count": record["count"], "tips": tencentMapsPOIs(record["data"])}
	case "ip_locate":
		return map[string]any{
			"ip": result["ip"], "location": tencentMapsLocation(result["location"]), "adInfo": result["ad_info"],
		}
	case "district_search":
		return map[string]any{"dataVersion": record["data_version"], "result": record["result"]}
	case "weather":
		return map[string]any{
			"realtime": result["realtime"], "forecast": result["forecast"], "forecastHours": result["forecast_hours"],
		}
	case "distance_matrix":
		rows := []any{}
		if result != nil {
			for _, value := range tencentMapsArray(result["rows"]) {
				row, _ := value.(map[string]any)
				elements := []any{}
				for _, raw := range tencentMapsArray(row["elements"]) {
					element, _ := raw.(map[string]any)
					elements = append(elements, map[string]any{
						"distance": element["distance"], "duration": element["duration"], "status": element["status"],
					})
				}
				rows = append(rows, map[string]any{"elements": elements})
			}
		}
		return map[string]any{"rows": rows}
	default:
		return record
	}
}

func tencentMapsPOIs(value any) []any {
	out := []any{}
	for _, item := range tencentMapsArray(value) {
		out = append(out, tencentMapsPOI(item))
	}
	return out
}

func tencentMapsPOI(value any) map[string]any {
	item, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	adInfo, _ := item["ad_info"].(map[string]any)
	return map[string]any{
		"id": item["id"], "name": item["title"], "address": item["address"], "category": item["category"],
		"categoryCode": item["category_code"], "type": item["type"], "adcode": adInfo["adcode"],
		"location": tencentMapsLocation(item["location"]), "distance": item["_distance"],
		"province": adInfo["province"], "city": adInfo["city"], "district": adInfo["district"],
	}
}

func tencentMapsLocation(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	lat := providers.ProviderQueryString(object["lat"])
	lng := providers.ProviderQueryString(object["lng"])
	if lat == "" || lng == "" {
		return nil
	}
	return lat + "," + lng
}

func tencentMapsArray(value any) []any {
	items, ok := value.([]any)
	if ok {
		return items
	}
	if value == nil {
		return nil
	}
	return []any{value}
}

func tencentMapsRegionBoundary(region string, autoExtend *int, bias string) string {
	if bias == "" && autoExtend == nil {
		return "region(" + region + ")"
	}
	extend := 1
	if autoExtend != nil {
		extend = *autoExtend
	}
	if bias == "" {
		return "region(" + region + "," + strconv.Itoa(extend) + ")"
	}
	return "region(" + region + "," + strconv.Itoa(extend) + "," + bias + ")"
}

func tencentMapsNearbyBoundary(location string, radius int, autoExtend bool, present bool) string {
	if !present {
		return "nearby(" + location + "," + strconv.Itoa(radius) + ")"
	}
	flag := 0
	if autoExtend {
		flag = 1
	}
	return "nearby(" + location + "," + strconv.Itoa(radius) + "," + strconv.Itoa(flag) + ")"
}

func tencentMapsCoordinateLimits(from, to string) error {
	count := func(value string) int {
		n := 0
		for _, part := range strings.Split(value, ";") {
			if strings.TrimSpace(part) != "" {
				n++
			}
		}
		return n
	}
	fromCount, toCount := count(from), count(to)
	if fromCount <= 1 || toCount <= 1 {
		if fromCount > 200 || toCount > 200 {
			return contract.Errorf(contract.ErrInvalidInput, "distance_matrix supports at most 200 coordinates for one-to-many or many-to-one requests.")
		}
		return nil
	}
	if fromCount > 50 || toCount > 50 || fromCount*toCount > 625 {
		return contract.Errorf(contract.ErrInvalidInput, "distance_matrix supports at most 625 origin-destination pairs and 50 coordinates per side.")
	}
	return nil
}
