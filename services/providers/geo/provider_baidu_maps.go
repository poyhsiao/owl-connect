package geo

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const baiduMapsAPIBaseURL = "https://api.map.baidu.com"

// Baidu Maps status codes, grouped the way the upstream error table groups
// them (https://lbsyun.baidu.com/faq/api).
var baiduMapsAuthStatuses = map[int]struct{}{
	1: {}, 2: {}, 101: {}, 102: {}, 200: {}, 201: {}, 210: {}, 211: {}, 240: {}, 250: {},
	251: {}, 260: {}, 403: {}, 404: {}, 500: {}, 501: {}, 2000: {},
}

var baiduMapsRateLimitStatuses = map[int]struct{}{
	301: {}, 302: {}, 401: {}, 402: {}, 502: {}, 503: {},
}

var baiduMapsInputStatuses = map[int]struct{}{
	3: {}, 4: {}, 5: {}, 6: {}, 7: {}, 8: {}, 9: {}, 10: {}, 11: {}, 12: {}, 13: {},
	21: {}, 22: {}, 23: {}, 24: {}, 25: {}, 26: {}, 27: {}, 28: {}, 29: {},
}

type baiduMapsCredential struct {
	APIKey string `json:"apiKey"`
	SK     string `json:"sk"`
}

// baiduMapsExecutor implements the Baidu Maps geocoding, place search,
// district, weather and direction actions.
type baiduMapsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBaiduMapsExecutor() *baiduMapsExecutor {
	return &baiduMapsExecutor{client: http.DefaultClient, baseURL: baiduMapsAPIBaseURL}
}

func (e *baiduMapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Baidu Maps", providers.APIKeyQuery("ak"))
	if err != nil {
		return nil, err
	}
	sk := baiduMapsSK(req.Credentials)

	switch req.ActionID {
	case "baidu_maps.geocode":
		return e.geocode(ctx, req.Input, sk, secret)
	case "baidu_maps.reverse_geocode":
		return e.reverseGeocode(ctx, req.Input, sk, secret)
	case "baidu_maps.search_places":
		return e.placeSearch(ctx, req.Input, "region", sk, secret)
	case "baidu_maps.search_places_around":
		return e.placeSearch(ctx, req.Input, "around", sk, secret)
	case "baidu_maps.search_places_polygon":
		return e.placeSearch(ctx, req.Input, "polygon", sk, secret)
	case "baidu_maps.get_place_detail":
		return e.getPlaceDetail(ctx, req.Input, sk, secret)
	case "baidu_maps.input_tips":
		return e.inputTips(ctx, req.Input, sk, secret)
	case "baidu_maps.ip_locate":
		return e.ipLocate(ctx, req.Input, sk, secret)
	case "baidu_maps.district_search":
		return e.districtSearch(ctx, req.Input, sk, secret)
	case "baidu_maps.weather":
		return e.weather(ctx, req.Input, sk, secret)
	case "baidu_maps.route_driving":
		return e.route(ctx, "driving", req.Input, sk, secret)
	case "baidu_maps.route_walking":
		return e.route(ctx, "walking", req.Input, sk, secret)
	case "baidu_maps.route_bicycling":
		return e.route(ctx, "riding", req.Input, sk, secret)
	case "baidu_maps.route_transit":
		return e.route(ctx, "transit", req.Input, sk, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *baiduMapsExecutor) geocode(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	address, err := providers.ProviderInputString(input, "address")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("address", address)
	baiduMapsSetString(query, "city", input, "city")
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/geocoding/v3/", query, sk, secret)
	if err != nil {
		return nil, err
	}
	result := baiduMapsRecord(payload["result"])

	return baiduMapsCompact(map[string]any{
		"status":        baiduMapsIntegerValue(payload["status"]),
		"location":      baiduMapsSerializeLatLng(result["location"]),
		"precise":       baiduMapsIntegerValue(result["precise"]),
		"confidence":    baiduMapsIntegerValue(result["confidence"]),
		"comprehension": baiduMapsIntegerValue(result["comprehension"]),
		"result":        baiduMapsRecordOrNil(payload["result"]),
	}), nil
}

func (e *baiduMapsExecutor) reverseGeocode(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	location, err := providers.ProviderInputString(input, "location")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("location", location)
	baiduMapsSetString(query, "coordtype", input, "coordtype")
	if err := baiduMapsSetInt(query, "radius", input, "radius"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "extensions_poi", input, "extensions_poi", "extensionsPoi"); err != nil {
		return nil, err
	}
	baiduMapsSetString(query, "poi_types", input, "poi_types", "poiTypes")
	baiduMapsSetString(query, "language", input, "language")
	if err := baiduMapsSetInt(query, "latest_admin", input, "latest_admin", "latestAdmin"); err != nil {
		return nil, err
	}
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/reverse_geocoding/v3/", query, sk, secret)
	if err != nil {
		return nil, err
	}
	result := baiduMapsRecord(payload["result"])

	return baiduMapsCompact(map[string]any{
		"status":              baiduMapsIntegerValue(payload["status"]),
		"formatted_address":   baiduMapsStringValue(result["formatted_address"]),
		"addressComponent":    baiduMapsRecordOrNil(result["addressComponent"]),
		"pois":                baiduMapsArray(result["pois"]),
		"roads":               baiduMapsArray(result["roads"]),
		"poiRegions":          baiduMapsArray(result["poiRegions"]),
		"sematic_description": baiduMapsStringValue(result["sematic_description"]),
		"cityCode":            baiduMapsIntegerValue(result["cityCode"]),
	}), nil
}

func (e *baiduMapsExecutor) placeSearch(ctx context.Context, input map[string]any, variant string, sk, secret string) (any, error) {
	keyword, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("query", keyword)
	switch variant {
	case "region":
		baiduMapsSetString(query, "region", input, "region")
	case "around":
		location, err := providers.ProviderInputString(input, "location")
		if err != nil {
			return nil, err
		}
		query.Set("location", location)
		if err := baiduMapsSetInt(query, "radius", input, "radius"); err != nil {
			return nil, err
		}
	case "polygon":
		bounds, err := providers.ProviderInputString(input, "bounds")
		if err != nil {
			return nil, err
		}
		query.Set("bounds", bounds)
	}
	if err := baiduMapsSetInt(query, "radius_limit", input, "radius_limit", "radiusLimit"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "city_limit", input, "city_limit", "cityLimit"); err != nil {
		return nil, err
	}
	query.Set("output", "json")
	baiduMapsSetString(query, "filter", input, "filter")
	baiduMapsSetStringLike(query, "scope", input, "scope")
	baiduMapsSetString(query, "coord_type", input, "coord_type", "coordType")
	baiduMapsSetString(query, "ret_coordtype", input, "ret_coordtype", "retCoordtype")
	if err := baiduMapsSetInt(query, "page_size", input, "page_size", "pageSize"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "page_num", input, "page_num", "pageNum"); err != nil {
		return nil, err
	}
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/place/v2/search", query, sk, secret)
	if err != nil {
		return nil, err
	}

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"total":   baiduMapsIntegerValue(payload["total"]),
		"results": baiduMapsArray(payload["results"]),
	}), nil
}

func (e *baiduMapsExecutor) getPlaceDetail(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	uid, err := providers.ProviderInputString(input, "uid")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("uid", uid)
	baiduMapsSetStringLike(query, "scope", input, "scope")
	query.Set("output", "json")
	baiduMapsSetString(query, "coord_type", input, "coord_type", "coordType")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/place/v2/detail", query, sk, secret)
	if err != nil {
		return nil, err
	}

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"result":  baiduMapsRecordOrNil(payload["result"]),
	}), nil
}

func (e *baiduMapsExecutor) inputTips(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	keyword, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("query", keyword)
	baiduMapsSetString(query, "region", input, "region")
	if err := baiduMapsSetInt(query, "city_limit", input, "city_limit", "cityLimit"); err != nil {
		return nil, err
	}
	baiduMapsSetString(query, "location", input, "location")
	baiduMapsSetString(query, "coord_type", input, "coord_type", "coordType")
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/place/v2/suggestion", query, sk, secret)
	if err != nil {
		return nil, err
	}

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"result":  baiduMapsArray(payload["result"]),
	}), nil
}

func (e *baiduMapsExecutor) ipLocate(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	query := url.Values{}
	baiduMapsSetString(query, "ip", input, "ip")
	baiduMapsSetString(query, "coor", input, "coor")
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/location/ip", query, sk, secret)
	if err != nil {
		return nil, err
	}
	content := baiduMapsRecord(payload["content"])
	addressDetail := baiduMapsRecord(content["address_detail"])
	point := baiduMapsRecord(content["point"])

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"address": baiduMapsStringValue(payload["address"]),
		"content": baiduMapsCompact(map[string]any{
			"address": baiduMapsStringValue(content["address"]),
			"point": baiduMapsCompact(map[string]any{
				"x": baiduMapsNumberValue(point["x"]),
				"y": baiduMapsNumberValue(point["y"]),
			}),
			"address_detail": baiduMapsCompact(map[string]any{
				"city":      baiduMapsStringValue(addressDetail["city"]),
				"city_code": baiduMapsIntegerValue(addressDetail["city_code"]),
				"province":  baiduMapsStringValue(addressDetail["province"]),
			}),
		}),
	}), nil
}

func (e *baiduMapsExecutor) districtSearch(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	keyword, err := providers.ProviderInputString(input, "keyword")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("keyword", keyword)
	if err := baiduMapsSetInt(query, "sub_admin", input, "sub_admin", "subAdmin"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "extensions_code", input, "extensions_code", "extensionsCode"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "boundary", input, "boundary"); err != nil {
		return nil, err
	}
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/api_region_search/v1/", query, sk, secret)
	if err != nil {
		return nil, err
	}
	districts := payload["districts"]
	if districts == nil {
		districts = payload["result"]
	}

	return baiduMapsCompact(map[string]any{
		"status":      baiduMapsIntegerValue(payload["status"]),
		"message":     baiduMapsStringValue(payload["message"]),
		"result_size": baiduMapsIntegerValue(payload["result_size"]),
		"districts":   baiduMapsArray(districts),
	}), nil
}

func (e *baiduMapsExecutor) weather(ctx context.Context, input map[string]any, sk, secret string) (any, error) {
	districtID := baiduMapsFirstString(input, "district_id", "districtId")
	locationInput := strings.TrimSpace(providers.ProviderOptionalString(input, "location"))
	if districtID == "" && locationInput == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "either location or district_id is required.")
	}
	query := url.Values{}
	if districtID != "" {
		query.Set("district_id", districtID)
	}
	if locationInput != "" {
		query.Set("location", locationInput)
	}
	baiduMapsSetString(query, "data_type", input, "data_type", "dataType")
	baiduMapsSetString(query, "coordtype", input, "coordtype", "coord_type", "coordType")
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/weather/v1/", query, sk, secret)
	if err != nil {
		return nil, err
	}
	result := baiduMapsRecord(payload["result"])
	locationValue := result["location"]
	if locationValue == nil {
		locationValue = result["address"]
	}
	location := baiduMapsRecord(locationValue)
	alerts := baiduMapsOptionalArray(result["alerts"])
	if alerts == nil {
		alerts = baiduMapsOptionalArray(result["alert"])
	}

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"result": baiduMapsCompact(map[string]any{
			"location": baiduMapsCompact(map[string]any{
				"country":  baiduMapsStringValue(location["country"]),
				"province": baiduMapsStringValue(location["province"]),
				"city":     baiduMapsStringValue(location["city"]),
				"name":     baiduMapsStringValue(location["name"]),
				"id":       baiduMapsStringLikeValue(location["id"]),
			}),
			"now":            baiduMapsRecordOrNil(result["now"]),
			"forecasts":      baiduMapsOptionalArray(result["forecasts"]),
			"forecast_hours": baiduMapsOptionalArray(result["forecast_hours"]),
			"alerts":         alerts,
			"indexes":        baiduMapsOptionalArray(result["indexes"]),
		}),
	}), nil
}

func (e *baiduMapsExecutor) route(ctx context.Context, mode string, input map[string]any, sk, secret string) (any, error) {
	origin, err := providers.ProviderInputString(input, "origin")
	if err != nil {
		return nil, err
	}
	destination, err := providers.ProviderInputString(input, "destination")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("origin", origin)
	query.Set("destination", destination)
	baiduMapsSetString(query, "origin_uid", input, "origin_uid", "originUid")
	baiduMapsSetString(query, "destination_uid", input, "destination_uid", "destinationUid")
	baiduMapsSetString(query, "waypoints", input, "waypoints")
	if err := baiduMapsSetInt(query, "tactics", input, "tactics"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "tactics_in_city", input, "tactics_in_city", "tacticsInCity"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "tactics_inter_city", input, "tactics_inter_city", "tacticsInterCity"); err != nil {
		return nil, err
	}
	if err := baiduMapsSetInt(query, "alternatives", input, "alternatives"); err != nil {
		return nil, err
	}
	baiduMapsSetString(query, "departure_time", input, "departure_time", "departureTime")
	baiduMapsSetString(query, "plate_number", input, "plate_number", "plateNumber")
	if err := baiduMapsSetInt(query, "traffic_policy", input, "traffic_policy", "trafficPolicy"); err != nil {
		return nil, err
	}
	baiduMapsSetString(query, "coord_type", input, "coord_type", "coordType")
	query.Set("output", "json")
	query.Set("ak", secret)

	payload, err := e.get(ctx, "/directionlite/v1/"+mode, query, sk, secret)
	if err != nil {
		return nil, err
	}
	result := baiduMapsRecord(payload["result"])

	return baiduMapsCompact(map[string]any{
		"status":  baiduMapsIntegerValue(payload["status"]),
		"message": baiduMapsStringValue(payload["message"]),
		"result": baiduMapsCompact(map[string]any{
			"origin":      baiduMapsRecordOrNil(result["origin"]),
			"destination": baiduMapsRecordOrNil(result["destination"]),
			"routes":      baiduMapsArray(result["routes"]),
		}),
	}), nil
}

func (e *baiduMapsExecutor) get(ctx context.Context, path string, query url.Values, sk, secret string) (map[string]any, error) {
	signed := baiduMapsSignQuery(path, query, sk)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + baiduMapsQueryString(signed),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, sk), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "Baidu Maps request failed.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Baidu Maps returned a non-object JSON response.")
	}
	code, hasCode := baiduMapsInteger(record["status"])
	if status < 200 || status >= 300 || !hasCode || code != 0 {
		return nil, baiduMapsRequestError(status, record, secret, sk)
	}

	return record, nil
}

func baiduMapsRequestError(httpStatus int, payload map[string]any, secret, sk string) error {
	code, hasCode := baiduMapsInteger(payload["status"])
	message := baiduMapsTrimmedString(payload["message"])
	if message == "" {
		if hasCode {
			message = fmt.Sprintf("Baidu Maps request failed with %d", code)
		} else {
			message = fmt.Sprintf("Baidu Maps request failed with %d", httpStatus)
		}
	}
	text := providers.ProviderRedactKey(message, secret)
	text = providers.ProviderRedactKey(text, sk)

	if hasCode {
		switch {
		case baiduMapsStatusIn(baiduMapsRateLimitStatuses, code) || httpStatus == http.StatusTooManyRequests:
			return providers.ProviderStatusError(http.StatusTooManyRequests, text)
		case baiduMapsStatusIn(baiduMapsInputStatuses, code):
			return contract.Errorf(contract.ErrInvalidInput, "%s", text)
		case baiduMapsStatusIn(baiduMapsAuthStatuses, code):
			return providers.ProviderStatusError(http.StatusUnauthorized, text)
		default:
			return contract.Errorf(contract.ErrProviderRequest, "%s", text)
		}
	}
	if httpStatus >= 400 {
		return providers.ProviderStatusError(httpStatus, text)
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", text)
}

func baiduMapsStatusIn(set map[int]struct{}, code int) bool {
	_, ok := set[code]

	return ok
}

func baiduMapsSK(credentials string) string {
	var credential baiduMapsCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ""
	}

	return strings.TrimSpace(credential.SK)
}

func baiduMapsSignQuery(path string, query url.Values, sk string) url.Values {
	if sk == "" {
		return query
	}
	signed := baiduMapsCloneQuery(query)
	signed.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	sn := baiduMapsSN(path, baiduMapsQueryString(signed), sk)
	signed.Set("sn", sn)

	return signed
}

func baiduMapsSignProxyQuery(path string, query url.Values, sk string) url.Values {
	if sk == "" {
		return query
	}
	signed := baiduMapsCloneQuery(query)
	signed.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	// The proxy forwards url.Values.Encode() verbatim, so the signature must be
	// computed over exactly those bytes.
	sn := baiduMapsSN(path, signed.Encode(), sk)
	signed.Set("sn", sn)

	return signed
}

func baiduMapsSN(path, encodedQuery, sk string) string {
	sum := md5.Sum([]byte(baiduMapsURLEncode(path + "?" + encodedQuery + sk)))

	return hex.EncodeToString(sum[:])
}

func baiduMapsCloneQuery(query url.Values) url.Values {
	cloned := make(url.Values, len(query))
	for key, values := range query {
		cloned[key] = append([]string(nil), values...)
	}

	return cloned
}

// baiduMapsQueryString serializes like PHP http_build_query: sorted keys,
// insertion order within a key, and RFC-1738 encoding.
func baiduMapsQueryString(query url.Values) string {
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		for _, value := range query[key] {
			parts = append(parts, baiduMapsURLEncode(key)+"="+baiduMapsURLEncode(value))
		}
	}

	return strings.Join(parts, "&")
}

// baiduMapsURLEncode matches PHP urlencode(): spaces become "+" and only
// [A-Za-z0-9-_.] stay unescaped.
func baiduMapsURLEncode(value string) string {
	var builder strings.Builder
	for index := range len(value) {
		char := value[index]
		switch {
		case char >= 'A' && char <= 'Z', char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '-', char == '_', char == '.':
			builder.WriteByte(char)
		case char == ' ':
			builder.WriteByte('+')
		default:
			fmt.Fprintf(&builder, "%%%02X", char)
		}
	}

	return builder.String()
}

func baiduMapsSetString(query url.Values, key string, input map[string]any, names ...string) {
	for _, name := range names {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			query.Set(key, value)

			return
		}
	}
}

func baiduMapsSetInt(query url.Values, key string, input map[string]any, names ...string) error {
	for _, name := range names {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			query.Set(key, strconv.Itoa(value))

			return nil
		}
	}

	return nil
}

func baiduMapsSetStringLike(query url.Values, key string, input map[string]any, names ...string) {
	for _, name := range names {
		value, ok := input[name]
		if !ok || value == nil {
			continue
		}
		if text := baiduMapsStringLike(value); text != "" {
			query.Set(key, text)

			return
		}
	}
}

func baiduMapsFirstString(input map[string]any, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			return value
		}
	}

	return ""
}

func baiduMapsStringLike(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		if typed == math.Trunc(typed) {
			return strconv.Itoa(int(typed))
		}
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	}

	return ""
}

func baiduMapsCompact(fields map[string]any) map[string]any {
	for key, value := range fields {
		if value == nil {
			delete(fields, key)
		}
	}

	return fields
}

func baiduMapsTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func baiduMapsStringValue(value any) any {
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

func baiduMapsStringLikeValue(value any) any {
	text := baiduMapsStringLike(value)
	if text == "" {
		return nil
	}

	return text
}

func baiduMapsRecord(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

func baiduMapsRecordOrNil(value any) any {
	if object := baiduMapsRecord(value); object != nil {
		return object
	}

	return nil
}

func baiduMapsArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func baiduMapsOptionalArray(value any) any {
	if items, ok := value.([]any); ok {
		return items
	}

	return nil
}

func baiduMapsInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == math.Trunc(typed) {
			return int(typed), true
		}
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err == nil {
			return int(parsed), true
		}
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func baiduMapsIntegerValue(value any) any {
	if integer, ok := baiduMapsInteger(value); ok {
		return integer
	}

	return nil
}

func baiduMapsNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed, true
		}
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		if err == nil {
			return parsed, true
		}
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err == nil {
			return parsed, true
		}
	}

	return 0, false
}

func baiduMapsNumberValue(value any) any {
	if number, ok := baiduMapsNumber(value); ok {
		return number
	}

	return nil
}

func baiduMapsSerializeLatLng(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	record := baiduMapsRecord(value)
	if record == nil {
		return nil
	}
	latitude, okLatitude := baiduMapsNumber(record["lat"])
	if !okLatitude {
		latitude, okLatitude = baiduMapsNumber(record["y"])
	}
	longitude, okLongitude := baiduMapsNumber(record["lng"])
	if !okLongitude {
		longitude, okLongitude = baiduMapsNumber(record["x"])
	}
	if !okLatitude || !okLongitude {
		return nil
	}

	return strconv.FormatFloat(latitude, 'f', -1, 64) + "," + strconv.FormatFloat(longitude, 'f', -1, 64)
}

// baiduMapsProxy forwards caller requests to Baidu Maps with the Connection's
// AK as the ak query parameter, signing them with the optional SK.
type baiduMapsProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewBaiduMapsProxy() *baiduMapsProxy {
	return &baiduMapsProxy{
		baseURL: baiduMapsAPIBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *baiduMapsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Baidu Maps")
	if err != nil {
		return nil, err
	}
	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The proxy endpoint is invalid.")
	}
	path := endpoint
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	query := url.Values{}
	for name, values := range parsed.Query() {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	sk := baiduMapsSK(req.Credentials)
	query.Set("ak", apiKey)
	req.Path = path
	req.Query = baiduMapsSignProxyQuery(path, query, sk)
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Baidu Maps Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, sk), apiKey)
	}
	body := providers.ProviderRedactKey(string(response.Body), apiKey)
	response.Body = []byte(providers.ProviderRedactKey(body, sk))

	return response, nil
}
