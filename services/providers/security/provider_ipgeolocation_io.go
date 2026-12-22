package security

import (
	"app/services/contract"
	"app/services/providers"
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

func NewIpgeolocationIOExecutor() *ipgeolocationIOExecutor {
	return &ipgeolocationIOExecutor{client: http.DefaultClient, baseURL: ipgeolocationIOBaseURL}
}

func (e *ipgeolocationIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "IPGeolocation.io", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	if ip := providers.ProviderOptionalString(req.Input, "ip"); ip != "" {
		params.Set("ip", ip)
	}
	if _, present := req.Input["lat"]; present {
		lat, ok, err := providers.ProviderOptionalNumber(req.Input, "lat")
		if err != nil {
			return nil, err
		}
		if ok {
			if lat < -90 || lat > 90 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "lat must be between -90 and 90.")
			}
			params.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
		}
	}
	if _, present := req.Input["long"]; present {
		long, ok, err := providers.ProviderOptionalNumber(req.Input, "long")
		if err != nil {
			return nil, err
		}
		if ok {
			if long < -180 || long > 180 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "long must be between -180 and 180.")
			}
			params.Set("long", strconv.FormatFloat(long, 'f', -1, 64))
		}
	}
	if location := providers.ProviderOptionalString(req.Input, "location"); location != "" {
		params.Set("location", location)
	}

	switch req.ActionID {
	case "ipgeolocation_io.lookup_ip":
		path = "/v3/ipgeo"
		if fields := providers.ProviderStringListQuery(req.Input["fields"]); fields != "" {
			params.Set("fields", fields)
		}
		if excludes := providers.ProviderStringListQuery(req.Input["excludes"]); excludes != "" {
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
		if zone := providers.ProviderOptionalString(req.Input, "timeZone"); zone != "" {
			params.Set("tz", zone)
		}
	case "ipgeolocation_io.get_astronomy":
		path = "/v3/astronomy"
		if date := providers.ProviderOptionalString(req.Input, "date"); date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "date must use YYYY-MM-DD format.")
			}
			params.Set("date", date)
		}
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
		return nil, ipgeolocationIOResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IPGeolocation.io returned an invalid response.")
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

func ipgeolocationIOResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = providers.ProviderStringOrEmpty(object["message"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["error"])
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}

func ipgeolocationNormalize(payload map[string]any) map[string]any {
	location, _ := payload["location"].(map[string]any)
	if location == nil {
		location = payload
	}
	countryMetadata, _ := payload["country_metadata"].(map[string]any)

	return map[string]any{
		"ip":              providers.ProviderNullableString(payload["ip"]),
		"hostname":        providers.ProviderNullableString(payload["hostname"]),
		"continentCode":   providers.ProviderNullableString(location["continent_code"]),
		"continentName":   providers.ProviderNullableString(location["continent_name"]),
		"countryCode2":    providers.ProviderNullableString(location["country_code2"]),
		"countryCode3":    providers.ProviderNullableString(location["country_code3"]),
		"countryName":     providers.ProviderNullableString(location["country_name"]),
		"stateProvince":   providers.ProviderNullableString(location["state_prov"]),
		"district":        providers.ProviderNullableString(location["district"]),
		"city":            providers.ProviderNullableString(location["city"]),
		"zipcode":         providers.ProviderNullableString(location["zipcode"]),
		"latitude":        providers.ProviderNullableNumber(location["latitude"]),
		"longitude":       providers.ProviderNullableNumber(location["longitude"]),
		"callingCode":     providers.ProviderNullableString(countryMetadata["calling_code"]),
		"countryFlag":     providers.ProviderNullableString(location["country_flag"]),
		"countryMetadata": providers.ProviderNullableObject(payload["country_metadata"]),
		"network":         providers.ProviderNullableObject(payload["network"]),
		"asn":             providers.ProviderNullableObject(payload["asn"]),
		"company":         providers.ProviderNullableObject(payload["company"]),
		"timeZone":        providers.ProviderNullableObject(payload["time_zone"]),
		"currency":        providers.ProviderNullableObject(payload["currency"]),
		"security":        providers.ProviderNullableObject(payload["security"]),
		"abuse":           providers.ProviderNullableObject(payload["abuse"]),
		"userAgent":       providers.ProviderNullableObject(payload["user_agent"]),
		"raw":             payload,
	}
}

func ipgeolocationTimeZone(payload map[string]any) map[string]any {
	return map[string]any{
		"timeZone":     providers.ProviderNullableString(payload["timezone"]),
		"date":         providers.ProviderNullableString(payload["date"]),
		"dateTime":     providers.ProviderNullableString(payload["date_time"]),
		"dateTimeTxt":  providers.ProviderNullableString(payload["date_time_txt"]),
		"dateTimeWti":  providers.ProviderNullableString(payload["date_time_wti"]),
		"dateTimeYmd":  providers.ProviderNullableString(payload["date_time_ymd"]),
		"dateTimeUnix": providers.ProviderNullableNumber(payload["date_time_unix"]),
		"time24":       providers.ProviderNullableString(payload["time_24"]),
		"time12":       providers.ProviderNullableString(payload["time_12"]),
		"week":         providers.ProviderNullableNumber(payload["week"]),
		"month":        providers.ProviderNullableNumber(payload["month"]),
		"year":         providers.ProviderNullableNumber(payload["year"]),
		"yearAbbr":     providers.ProviderNullableString(payload["year_abbr"]),
		"isDst":        providers.ProviderNullableBool(payload["is_dst"]),
		"dstSavings":   providers.ProviderNullableNumber(payload["dst_savings"]),
		"geo":          providers.ProviderNullableObject(payload["geo"]),
		"raw":          payload,
	}
}

func ipgeolocationAstronomy(payload map[string]any) map[string]any {
	return map[string]any{
		"location":                   providers.ProviderNullableObject(payload["location"]),
		"date":                       providers.ProviderNullableString(payload["date"]),
		"currentTime":                providers.ProviderNullableString(payload["current_time"]),
		"sunrise":                    providers.ProviderNullableString(payload["sunrise"]),
		"sunset":                     providers.ProviderNullableString(payload["sunset"]),
		"sunStatus":                  providers.ProviderNullableString(payload["sun_status"]),
		"solarNoon":                  providers.ProviderNullableString(payload["solar_noon"]),
		"dayLength":                  providers.ProviderNullableString(payload["day_length"]),
		"moonrise":                   providers.ProviderNullableString(payload["moonrise"]),
		"moonset":                    providers.ProviderNullableString(payload["moonset"]),
		"moonStatus":                 providers.ProviderNullableString(payload["moon_status"]),
		"moonPhase":                  providers.ProviderNullableString(payload["moon_phase"]),
		"moonIlluminationPercentage": providers.ProviderNullableNumber(payload["moon_illumination_percentage"]),
		"moonAngle":                  providers.ProviderNullableNumber(payload["moon_angle"]),
		"raw":                        payload,
	}
}
