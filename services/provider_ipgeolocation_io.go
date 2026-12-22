package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const ipgeolocationIOBaseURL = "https://api.ipgeolocation.io"

// ipgeolocationIOExecutor implements the IPGeolocation.io lookup actions.
type ipgeolocationIOExecutor struct {
	client  *http.Client
	baseURL string
}

func newIpgeolocationIOExecutor() *ipgeolocationIOExecutor {
	return &ipgeolocationIOExecutor{client: http.DefaultClient, baseURL: ipgeolocationIOBaseURL}
}

func (e *ipgeolocationIOExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "IPGeolocation.io", apiKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	if ip := providerOptionalString(req.Input, "ip"); ip != "" {
		params.Set("ip", ip)
	}
	if _, present := req.Input["lat"]; present {
		lat, ok, err := providerOptionalNumber(req.Input, "lat")
		if err != nil {
			return nil, err
		}
		if ok {
			if lat < -90 || lat > 90 {
				return nil, runtimeErr(ErrInvalidInput, "lat must be between -90 and 90.")
			}
			params.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
		}
	}
	if _, present := req.Input["long"]; present {
		long, ok, err := providerOptionalNumber(req.Input, "long")
		if err != nil {
			return nil, err
		}
		if ok {
			if long < -180 || long > 180 {
				return nil, runtimeErr(ErrInvalidInput, "long must be between -180 and 180.")
			}
			params.Set("long", strconv.FormatFloat(long, 'f', -1, 64))
		}
	}
	if location := providerOptionalString(req.Input, "location"); location != "" {
		params.Set("location", location)
	}

	switch req.ActionID {
	case "ipgeolocation_io.lookup_ip":
		path = "/v3/ipgeo"
		if fields := stringListQuery(req.Input["fields"]); fields != "" {
			params.Set("fields", fields)
		}
		if excludes := stringListQuery(req.Input["excludes"]); excludes != "" {
			params.Set("excludes", excludes)
		}
		includes := make([]string, 0, 6)
		for _, entry := range []struct {
			field string
			name  string
		}{
			{"includeHostname", "hostname"},
			{"includeGeoAccuracy", "geo_accuracy"},
			{"includeDmaCode", "dma_code"},
			{"includeSecurity", "security"},
			{"includeAbuse", "abuse"},
			{"includeUserAgent", "user_agent"},
		} {
			if enabled, _ := req.Input[entry.field].(bool); enabled {
				includes = append(includes, entry.name)
			}
		}
		if len(includes) > 0 {
			params.Set("include", strings.Join(includes, ","))
		}
	case "ipgeolocation_io.get_timezone":
		path = "/v3/timezone"
		if zone := providerOptionalString(req.Input, "timeZone"); zone != "" {
			params.Set("tz", zone)
		}
	case "ipgeolocation_io.get_astronomy":
		path = "/v3/astronomy"
		if date := providerOptionalString(req.Input, "date"); date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return nil, runtimeErr(ErrInvalidInput, "date must use YYYY-MM-DD format.")
			}
			params.Set("date", date)
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, ipgeolocationIOResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "IPGeolocation.io returned an invalid response.")
	}

	switch req.ActionID {
	case "ipgeolocation_io.lookup_ip":
		return map[string]any{"geolocation": ipgeolocationNormalize(object)}, nil
	case "ipgeolocation_io.get_timezone":
		return map[string]any{"timeZone": ipgeolocationTimeZone(object)}, nil
	default:
		return map[string]any{"astronomy": ipgeolocationAstronomy(object)}, nil
	}
}

func stringListQuery(value any) string {
	items, _ := value.([]any)
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}

	return strings.Join(values, ",")
}

func ipgeolocationIOResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = stringOrEmpty(object["message"])
		if message == "" {
			message = stringOrEmpty(object["error"])
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providerStatusError(status, message)
}

func ipgeolocationNormalize(payload map[string]any) map[string]any {
	location, _ := payload["location"].(map[string]any)
	if location == nil {
		location = payload
	}
	countryMetadata, _ := payload["country_metadata"].(map[string]any)

	return map[string]any{
		"ip":              nullableString(payload["ip"]),
		"hostname":        nullableString(payload["hostname"]),
		"continentCode":   nullableString(location["continent_code"]),
		"continentName":   nullableString(location["continent_name"]),
		"countryCode2":    nullableString(location["country_code2"]),
		"countryCode3":    nullableString(location["country_code3"]),
		"countryName":     nullableString(location["country_name"]),
		"stateProvince":   nullableString(location["state_prov"]),
		"district":        nullableString(location["district"]),
		"city":            nullableString(location["city"]),
		"zipcode":         nullableString(location["zipcode"]),
		"latitude":        nullableNumber(location["latitude"]),
		"longitude":       nullableNumber(location["longitude"]),
		"callingCode":     nullableString(countryMetadata["calling_code"]),
		"countryFlag":     nullableString(location["country_flag"]),
		"countryMetadata": nullableObject(payload["country_metadata"]),
		"network":         nullableObject(payload["network"]),
		"asn":             nullableObject(payload["asn"]),
		"company":         nullableObject(payload["company"]),
		"timeZone":        nullableObject(payload["time_zone"]),
		"currency":        nullableObject(payload["currency"]),
		"security":        nullableObject(payload["security"]),
		"abuse":           nullableObject(payload["abuse"]),
		"userAgent":       nullableObject(payload["user_agent"]),
		"raw":             payload,
	}
}

func ipgeolocationTimeZone(payload map[string]any) map[string]any {
	return map[string]any{
		"timeZone":     nullableString(payload["timezone"]),
		"date":         nullableString(payload["date"]),
		"dateTime":     nullableString(payload["date_time"]),
		"dateTimeTxt":  nullableString(payload["date_time_txt"]),
		"dateTimeWti":  nullableString(payload["date_time_wti"]),
		"dateTimeYmd":  nullableString(payload["date_time_ymd"]),
		"dateTimeUnix": nullableNumber(payload["date_time_unix"]),
		"time24":       nullableString(payload["time_24"]),
		"time12":       nullableString(payload["time_12"]),
		"week":         nullableNumber(payload["week"]),
		"month":        nullableNumber(payload["month"]),
		"year":         nullableNumber(payload["year"]),
		"yearAbbr":     nullableString(payload["year_abbr"]),
		"isDst":        nullableBool(payload["is_dst"]),
		"dstSavings":   nullableNumber(payload["dst_savings"]),
		"geo":          nullableObject(payload["geo"]),
		"raw":          payload,
	}
}

func ipgeolocationAstronomy(payload map[string]any) map[string]any {
	return map[string]any{
		"location":                   nullableObject(payload["location"]),
		"date":                       nullableString(payload["date"]),
		"currentTime":                nullableString(payload["current_time"]),
		"sunrise":                    nullableString(payload["sunrise"]),
		"sunset":                     nullableString(payload["sunset"]),
		"sunStatus":                  nullableString(payload["sun_status"]),
		"solarNoon":                  nullableString(payload["solar_noon"]),
		"dayLength":                  nullableString(payload["day_length"]),
		"moonrise":                   nullableString(payload["moonrise"]),
		"moonset":                    nullableString(payload["moonset"]),
		"moonStatus":                 nullableString(payload["moon_status"]),
		"moonPhase":                  nullableString(payload["moon_phase"]),
		"moonIlluminationPercentage": nullableNumber(payload["moon_illumination_percentage"]),
		"moonAngle":                  nullableNumber(payload["moon_angle"]),
		"raw":                        payload,
	}
}

func nullableObject(value any) any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return nil
}

func nullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}
