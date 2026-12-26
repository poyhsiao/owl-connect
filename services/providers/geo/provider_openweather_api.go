package geo

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	openweatherAPIBaseURL      = "https://api.openweathermap.org"
	openweatherAPITileBaseURL  = "https://tile.openweathermap.org"
	openweatherMaxTileBytes    = 5 * 1024 * 1024
	openweatherTriggersRetired = "OpenWeather retired Weather Triggers API on August 1, 2025; this action is no longer available."
)

type openweatherAPIExecutor struct {
	client      *http.Client
	baseURL     string
	tileBaseURL string
}

func NewOpenweatherAPIExecutor() *openweatherAPIExecutor {
	return &openweatherAPIExecutor{
		client:      http.DefaultClient,
		baseURL:     openweatherAPIBaseURL,
		tileBaseURL: openweatherAPITileBaseURL,
	}
}

func (e *openweatherAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenWeather", providers.APIKeyQuery("appid"))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "openweather_api.get_weather_triggers" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", openweatherTriggersRetired)
	}

	var path string
	var query url.Values
	var body any
	method := http.MethodGet
	binary := false
	input := req.Input
	switch req.ActionID {
	case "openweather_api.get_geocoding_direct":
		q, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		path, query = "/geo/1.0/direct", url.Values{"q": {q}}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
	case "openweather_api.get_geocoding_reverse":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		path, query = "/geo/1.0/reverse", url.Values{"lat": {lat}, "lon": {lon}}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
	case "openweather_api.get_geocoding_by_zip":
		zip, err := providers.ProviderInputString(input, "zip")
		if err != nil {
			return nil, err
		}
		path, query = "/geo/1.0/zip", url.Values{"zip": {zip}}
	case "openweather_api.get_current_weather":
		selector, err := openweatherLocationQuery(input)
		if err != nil {
			return nil, err
		}
		path, query = "/data/2.5/weather", selector
		openweatherOptionalQuery(query, input, "units", "lang")
	case "openweather_api.get_5_day_forecast":
		selector, err := openweatherLocationQuery(input)
		if err != nil {
			return nil, err
		}
		if err := openweatherValidateMode(input["mode"]); err != nil {
			return nil, err
		}
		path, query = "/data/2.5/forecast", selector
		openweatherOptionalQuery(query, input, "mode", "units", "lang")
	case "openweather_api.get_circle_city_weather":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		if err := openweatherValidateMode(input["mode"]); err != nil {
			return nil, err
		}
		path, query = "/data/2.5/find", url.Values{"lat": {lat}, "lon": {lon}}
		openweatherOptionalQuery(query, input, "cnt", "mode", "units", "lang")
	case "openweather_api.get_air_pollution_current", "openweather_api.get_air_pollution_forecast":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		path, query = "/data/2.5/air_pollution", url.Values{"lat": {lat}, "lon": {lon}}
		if req.ActionID == "openweather_api.get_air_pollution_forecast" {
			path += "/forecast"
		}
	case "openweather_api.get_air_pollution_history":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		start, err := openweatherRequiredInt(input, "start")
		if err != nil {
			return nil, err
		}
		end, err := openweatherRequiredInt(input, "end")
		if err != nil {
			return nil, err
		}
		startNum, _ := strconv.Atoi(start)
		endNum, _ := strconv.Atoi(end)
		if endNum < startNum {
			return nil, contract.Errorf(contract.ErrInvalidInput, "end must be greater than or equal to start.")
		}
		path = "/data/2.5/air_pollution/history"
		query = url.Values{"lat": {lat}, "lon": {lon}, "start": {start}, "end": {end}}
	case "openweather_api.get_uv_index":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		path = "/data/3.0/onecall"
		query = url.Values{"lat": {lat}, "lon": {lon}, "exclude": {"minutely,hourly,daily,alerts"}}
		openweatherOptionalQuery(query, input, "units", "lang")
	case "openweather_api.get_uv_index_forecast":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		count := 8
		if value, ok, err := providers.ProviderOptionalInt(input, "cnt"); err != nil {
			return nil, err
		} else if ok {
			count = value
		}
		path = "/data/3.0/onecall"
		query = url.Values{"lat": {lat}, "lon": {lon}, "exclude": {"current,minutely,hourly,alerts"}}
		openweatherOptionalQuery(query, input, "units", "lang")
		return e.uvIndexForecast(ctx, auth.QueryValue, secret, path, query, lat, lon, count)
	case "openweather_api.get_uv_index_history":
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		start, err := openweatherRequiredInt(input, "start")
		if err != nil {
			return nil, err
		}
		end, err := openweatherRequiredInt(input, "end")
		if err != nil {
			return nil, err
		}
		startNum, _ := strconv.Atoi(start)
		endNum, _ := strconv.Atoi(end)
		if endNum < startNum {
			return nil, contract.Errorf(contract.ErrInvalidInput, "end must be greater than or equal to start.")
		}
		query = url.Values{}
		openweatherOptionalQuery(query, input, "units", "lang")
		return e.uvIndexHistory(ctx, auth.QueryValue, secret, lat, lon, start, end, query)
	case "openweather_api.get_weather_map_tile":
		layer, err := providers.ProviderInputString(input, "layer")
		if err != nil {
			return nil, err
		}
		z, err := openweatherRequiredInt(input, "z")
		if err != nil {
			return nil, err
		}
		x, err := openweatherRequiredInt(input, "x")
		if err != nil {
			return nil, err
		}
		y, err := openweatherRequiredInt(input, "y")
		if err != nil {
			return nil, err
		}
		binary = true
		path = "/map/" + providers.JSEncode(layer) + "/" + z + "/" + x + "/" + y + ".png"
		query = url.Values{}
		if opacity, ok, err := providers.ProviderOptionalNumber(input, "opacity"); err != nil {
			return nil, err
		} else if ok {
			query.Set("opacity", strconv.FormatFloat(opacity, 'f', -1, 64))
		}
		openweatherOptionalQuery(query, input, "palette", "color", "fill", "format")
		if value, ok := input["fill_bound"].(bool); ok {
			query.Set("fill_bound", strconv.FormatBool(value))
		}
		if scale, ok, err := providers.ProviderOptionalInt(input, "scale"); err != nil {
			return nil, err
		} else if ok {
			query.Set("scale", strconv.Itoa(scale))
		}
	case "openweather_api.add_weather_station":
		externalID, err := providers.ProviderInputString(input, "external_id")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		latitude, err := openweatherRequiredNumberString(input, "latitude")
		if err != nil {
			return nil, err
		}
		longitude, err := openweatherRequiredNumberString(input, "longitude")
		if err != nil {
			return nil, err
		}
		altitude, err := openweatherRequiredNumberString(input, "altitude")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/data/3.0/stations"
		body = map[string]any{
			"external_id": externalID, "name": name,
			"latitude": latitude, "longitude": longitude, "altitude": altitude,
		}
	case "openweather_api.update_weather_station":
		id, err := providers.ProviderInputString(input, "station_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/data/3.0/stations/"+providers.JSEncode(id)
		update := map[string]any{}
		for _, key := range []string{"external_id", "name", "latitude", "longitude", "altitude"} {
			if value := input[key]; value != nil {
				update[key] = value
			}
		}
		if len(update) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of external_id, name, latitude, longitude, or altitude is required.")
		}
		body = update
	case "openweather_api.delete_weather_station":
		id, err := providers.ProviderInputString(input, "station_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/data/3.0/stations/"+providers.JSEncode(id)
	case "openweather_api.list_weather_stations":
		path = "/data/3.0/stations"
	case "openweather_api.get_weather_station":
		id, err := providers.ProviderInputString(input, "station_id")
		if err != nil {
			return nil, err
		}
		path = "/data/3.0/stations/" + providers.JSEncode(id)
	case "openweather_api.submit_station_measurements":
		items, ok := input["measurements"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "measurements must be a non-empty array of objects.")
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "measurements must contain only objects.")
			}
		}
		method, path, body = http.MethodPost, "/data/3.0/measurements", items
	case "openweather_api.get_station_measurements":
		stationID, err := providers.ProviderInputString(input, "station_id")
		if err != nil {
			return nil, err
		}
		measurementType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		limit, err := openweatherRequiredInt(input, "limit")
		if err != nil {
			return nil, err
		}
		from, err := openweatherRequiredInt(input, "from")
		if err != nil {
			return nil, err
		}
		to, err := openweatherRequiredInt(input, "to")
		if err != nil {
			return nil, err
		}
		fromNum, _ := strconv.Atoi(from)
		toNum, _ := strconv.Atoi(to)
		if toNum < fromNum {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to must be greater than or equal to from.")
		}
		path = "/data/3.0/measurements"
		query = url.Values{
			"station_id": {stationID}, "type": {measurementType},
			"limit": {limit}, "from": {from}, "to": {to},
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if query == nil {
		query = url.Values{}
	}
	query.Set(auth.QueryName, auth.QueryValue)
	base := e.baseURL
	if binary {
		base = e.tileBaseURL
	}
	target := strings.TrimRight(base, "/") + path + "?" + query.Encode()
	headers := map[string]string{}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	responseHeader := http.Header{}
	call := providers.ProviderCall{
		Method:         method,
		URL:            target,
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	}
	if binary {
		call.MaxResponseBytes = openweatherMaxTileBytes
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("OpenWeather", secret, status, payload), secret)
	}

	switch req.ActionID {
	case "openweather_api.get_geocoding_direct", "openweather_api.get_geocoding_reverse":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather geocoding response was not an array.")
		}
		locations := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather geocoding item was not an object.")
			}
			locations = append(locations, openweatherNormalizeLocation(record))
		}
		return map[string]any{"locations": locations}, nil
	case "openweather_api.get_geocoding_by_zip":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather zip geocoding response was not an object.")
		}
		return map[string]any{"location": openweatherNormalizeLocation(record)}, nil
	case "openweather_api.get_weather_map_tile":
		return map[string]any{
			"tileBase64":  base64.StdEncoding.EncodeToString(raw),
			"contentType": responseHeader.Get("content-type"),
		}, nil
	case "openweather_api.delete_weather_station":
		return map[string]any{"message": "Weather station deleted successfully."}, nil
	case "openweather_api.submit_station_measurements":
		return map[string]any{"message": "Measurements submitted successfully.", "success": true}, nil
	case "openweather_api.list_weather_stations":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather stations response was not an array.")
		}
		stations := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather station was not an object.")
			}
			stations = append(stations, openweatherNormalizeStation(record))
		}
		return map[string]any{"stations": stations}, nil
	case "openweather_api.get_weather_station", "openweather_api.add_weather_station", "openweather_api.update_weather_station":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather station response was not an object.")
		}
		return openweatherNormalizeStation(record), nil
	case "openweather_api.get_station_measurements":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather measurements response was not an array.")
		}
		measurements := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather measurement was not an object.")
			}
			measurements = append(measurements, openweatherNormalizeMeasurement(record))
		}
		return map[string]any{"measurements": measurements}, nil
	case "openweather_api.get_uv_index":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV response was not an object.")
		}
		current, ok := record["current"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather current UV was not an object.")
		}
		lat, _ := query["lat"]
		lon, _ := query["lon"]
		return openweatherUvPoint(lat[0], lon[0], current)
	default:
		if decodeErr != nil {
			return nil, providers.ProviderRedactError(decodeErr, secret)
		}
		return payload, nil
	}
}

func (e *openweatherAPIExecutor) uvIndexForecast(ctx context.Context, apiKey, secret, path string, query url.Values, lat, lon string, count int) (any, error) {
	q := url.Values{}
	for key, values := range query {
		q[key] = append([]string(nil), values...)
	}
	q.Set("appid", apiKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + q.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("OpenWeather", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV forecast response was not an object.")
	}
	daily, ok := record["daily"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather daily UV was not an array.")
	}
	if count > len(daily) {
		count = len(daily)
	}
	points := make([]any, 0, count)
	for _, item := range daily[:count] {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather daily UV entry was not an object.")
		}
		point, err := openweatherUvPoint(lat, lon, entry)
		if err != nil {
			return nil, err
		}
		points = append(points, point)
	}

	return map[string]any{"list": points}, nil
}

func (e *openweatherAPIExecutor) uvIndexHistory(ctx context.Context, apiKey, secret, lat, lon, start, end string, extra url.Values) (any, error) {
	startInt, _ := strconv.Atoi(start)
	endInt, _ := strconv.Atoi(end)
	timestamps := map[int]bool{}
	for ts := startInt; ts <= endInt; ts += 24 * 60 * 60 {
		timestamps[ts] = true
	}
	timestamps[endInt] = true
	ordered := make([]int, 0, len(timestamps))
	for ts := range timestamps {
		ordered = append(ordered, ts)
	}
	sort.Ints(ordered)
	points := make([]any, 0, len(ordered))
	for _, ts := range ordered {
		q := url.Values{}
		for key, values := range extra {
			q[key] = append([]string(nil), values...)
		}
		q.Set("appid", apiKey)
		q.Set("lat", lat)
		q.Set("lon", lon)
		q.Set("dt", strconv.Itoa(ts))
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet,
			URL:    strings.TrimRight(e.baseURL, "/") + "/data/3.0/onecall/timemachine?" + q.Encode(),
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		payload, decodeErr := providers.ProviderJSONValue(raw)
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderError("OpenWeather", secret, status, payload), secret)
		}
		if decodeErr != nil {
			return nil, providers.ProviderRedactError(decodeErr, secret)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV history response was not an object.")
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV history data was not an array.")
		}
		if len(items) > 0 {
			entry, ok := items[0].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV history item was not an object.")
			}
			point, err := openweatherUvPoint(lat, lon, entry)
			if err != nil {
				return nil, err
			}
			points = append(points, point)
		}
	}

	return map[string]any{"list": points}, nil
}

func openweatherLocationQuery(input map[string]any) (url.Values, error) {
	_, hasLat := input["lat"]
	_, hasLon := input["lon"]
	if hasLat != hasLon {
		return nil, contract.Errorf(contract.ErrInvalidInput, "lat and lon must be provided together.")
	}
	query := url.Values{}
	selectors := 0
	if q := providers.ProviderOptionalString(input, "q"); q != "" {
		query.Set("q", q)
		selectors++
	}
	if id, ok, err := providers.ProviderOptionalInt(input, "id"); err != nil {
		return nil, err
	} else if ok {
		query.Set("id", strconv.Itoa(id))
		selectors++
	}
	if zip := providers.ProviderOptionalString(input, "zip"); zip != "" {
		query.Set("zip", zip)
		selectors++
	}
	if hasLat {
		lat, lon, err := openweatherRequiredLatLon(input)
		if err != nil {
			return nil, err
		}
		query.Set("lat", lat)
		query.Set("lon", lon)
		selectors++
	}
	if selectors != 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of q, id, zip, or lat+lon is required.")
	}

	return query, nil
}

func openweatherRequiredLatLon(input map[string]any) (string, string, error) {
	lat, err := openweatherRequiredNumberString(input, "lat")
	if err != nil {
		return "", "", err
	}
	lon, err := openweatherRequiredNumberString(input, "lon")
	if err != nil {
		return "", "", err
	}

	return lat, lon, nil
}

func openweatherRequiredNumberString(input map[string]any, key string) (string, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}

	return strconv.FormatFloat(value, 'f', -1, 64), nil
}

func openweatherRequiredInt(input map[string]any, key string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}

	return strconv.Itoa(value), nil
}

func openweatherOptionalQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		switch typed := input[key].(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case int:
			query.Set(key, strconv.Itoa(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		}
	}
}

func openweatherValidateMode(value any) error {
	if text, ok := value.(string); ok && text != "" && text != "json" {
		return contract.Errorf(contract.ErrInvalidInput, "Only json mode is supported by this connector.")
	}

	return nil
}

func openweatherNormalizeLocation(record map[string]any) map[string]any {
	out := map[string]any{}
	if name, ok := record["name"].(string); ok {
		out["name"] = name
	}
	if localNames, ok := record["local_names"].(map[string]any); ok {
		out["local_names"] = localNames
	}
	if lat, ok, err := providers.ProviderOptionalNumber(record, "lat"); err == nil && ok {
		out["lat"] = lat
	}
	if lon, ok, err := providers.ProviderOptionalNumber(record, "lon"); err == nil && ok {
		out["lon"] = lon
	}
	if country, ok := record["country"].(string); ok {
		out["country"] = country
	}
	if state, ok := record["state"].(string); ok {
		out["state"] = state
	}
	if zip, ok := record["zip"].(string); ok {
		out["zip"] = zip
	}

	return out
}

func openweatherNormalizeStation(record map[string]any) map[string]any {
	out := map[string]any{}
	if id, ok := record["id"].(string); ok {
		out["id"] = id
	} else if id, ok := record["ID"].(string); ok {
		out["id"] = id
	}
	for _, key := range []string{"external_id", "name", "created_at", "updated_at", "user_id"} {
		if text, ok := record[key].(string); ok {
			out[key] = text
		}
	}
	for _, key := range []string{"latitude", "longitude", "altitude"} {
		if value, ok, err := providers.ProviderOptionalNumber(record, key); err == nil && ok {
			out[key] = value
		}
	}
	for _, key := range []string{"rank", "source_type"} {
		if value, ok, err := providers.ProviderOptionalInt(record, key); err == nil && ok {
			out[key] = value
		}
	}

	return out
}

func openweatherNormalizeMeasurement(record map[string]any) map[string]any {
	out := map[string]any{}
	if date, ok, err := providers.ProviderOptionalInt(record, "date"); err == nil && ok {
		out["date"] = date
	}
	for _, key := range []string{"type", "station_id"} {
		if text, ok := record[key].(string); ok {
			out[key] = text
		}
	}
	for _, key := range []string{"temp", "humidity", "pressure", "wind", "precipitation"} {
		if value, ok := record[key].(map[string]any); ok {
			out[key] = value
		}
	}

	return out
}

func openweatherUvPoint(lat, lon string, record map[string]any) (map[string]any, error) {
	dt, ok, err := providers.ProviderOptionalInt(record, "dt")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV timestamp is missing.")
	}
	uvi, ok, err := providers.ProviderOptionalNumber(record, "uvi")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenWeather UV value is missing.")
	}
	latFloat, _ := strconv.ParseFloat(lat, 64)
	lonFloat, _ := strconv.ParseFloat(lon, 64)

	return map[string]any{
		"lat": latFloat, "lon": lonFloat, "date": dt,
		"dateIso": time.Unix(int64(dt), 0).UTC().Format(time.RFC3339), "value": uvi,
	}, nil
}
