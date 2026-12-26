package security

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	ipinfoIOLegacyBaseURL    = "https://ipinfo.io"
	ipinfoIOLiteBaseURL      = "https://api.ipinfo.io/lite"
	ipinfoIOLookupBaseURL    = "https://api.ipinfo.io/lookup"
	ipinfoIOBatchLiteBaseURL = "https://api.ipinfo.io"
)

var (
	ipinfoIOCoreObjectFields  = map[string]bool{"geo": true, "as": true}
	ipinfoIOCoreNumberFields  = map[string]bool{"geo/latitude": true, "geo/longitude": true}
	ipinfoIOCoreBooleanFields = map[string]bool{
		"is_anonymous": true, "is_anycast": true, "is_hosting": true, "is_mobile": true, "is_satellite": true,
	}
	ipinfoIOPlusObjectFields  = map[string]bool{"geo": true, "as": true, "mobile": true, "anonymous": true}
	ipinfoIOPlusNumberFields  = map[string]bool{"geo/latitude": true, "geo/longitude": true, "geo/geoname_id": true, "geo/radius": true}
	ipinfoIOPlusBooleanFields = map[string]bool{
		"is_anonymous": true, "is_anycast": true, "is_hosting": true, "is_mobile": true, "is_satellite": true,
		"is_vpn": true, "is_proxy": true, "is_tor": true, "is_datacenter": true,
	}
)

var ipinfoIOLegacyTextFields = map[string]string{
	"get_current_ip":      "ip",
	"get_current_loc":     "loc",
	"get_current_region":  "region",
	"get_ip_by_ip":        "ip",
	"get_location_by_ip":  "loc",
	"get_city_by_ip":      "city",
	"get_region_by_ip":    "region",
	"get_country_by_ip":   "country",
	"get_postal_by_ip":    "postal",
	"get_timezone_by_ip":  "timezone",
	"get_hostname_by_ip":  "hostname",
	"get_org_by_ip":       "org",
}

type ipinfoIOExecutor struct {
	client           *http.Client
	legacyBaseURL    string
	liteBaseURL      string
	lookupBaseURL    string
	batchLiteBaseURL string
}

func NewIPInfoIOExecutor() *ipinfoIOExecutor {
	return &ipinfoIOExecutor{
		client:           http.DefaultClient,
		legacyBaseURL:    ipinfoIOLegacyBaseURL,
		liteBaseURL:      ipinfoIOLiteBaseURL,
		lookupBaseURL:    ipinfoIOLookupBaseURL,
		batchLiteBaseURL: ipinfoIOBatchLiteBaseURL,
	}
}

func (e *ipinfoIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "IPinfo")
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "ipinfo_io.")
	out, err := e.execute(ctx, action, req.Input, apiKey)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	return out, nil
}

func (e *ipinfoIOExecutor) execute(ctx context.Context, action string, input map[string]any, apiKey string) (any, error) {
	authHeader := map[string]string{"authorization": "Bearer " + apiKey}
	call := func(base string, segments []string, method string, body any, query map[string]string, authInQuery bool, expectJSON bool) (any, error) {
		headers := map[string]string{}
		if !authInQuery {
			headers = authHeader
		}
		url := strings.TrimRight(base, "/") + "/" + strings.Join(ipinfoIOEncodeSegments(segments), "/")
		q := ""
		if authInQuery {
			q = "token=" + providers.JSEncode(apiKey)
		}
		for k, v := range query {
			if q != "" {
				q += "&"
			}
			q += providers.JSEncode(k) + "=" + providers.JSEncode(v)
		}
		if q != "" {
			url += "?" + q
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: method, URL: url, Headers: headers, Body: body,
		})
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			message := ipinfoIOErrorMessage(raw)
			if message == "" {
				message = http.StatusText(status)
			}
			return nil, providers.ProviderStatusError(status, message)
		}
		if expectJSON {
			return providers.ProviderJSONValue(raw)
		}
		var text string
		if err := json.Unmarshal(raw, &text); err == nil {
			return text, nil
		}
		return strings.TrimSpace(string(raw)), nil
	}

	ipOrMe := func() string {
		if value := providers.ProviderOptionalString(input, "ip"); value != "" {
			return value
		}
		return "me"
	}
	requireIP := func() (string, error) {
		value, err := providers.ProviderInputString(input, "ip")
		return value, err
	}
	requireField := func() (string, error) {
		value, err := providers.ProviderInputString(input, "field")
		return value, err
	}
	stringArray := func(name string) ([]string, error) {
		items, ok := input[name].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
		}
		values := make([]string, 0, len(items))
		for _, item := range items {
			values = append(values, providers.ProviderStringValue(item))
		}
		return values, nil
	}
	recordOf := func(value any, label string) (map[string]any, error) {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s did not return an object.", label)
		}
		return object, nil
	}

	switch action {
	case "get_ip_info":
		ip := ipOrMe()
		lite, err := call(e.liteBaseURL, []string{ip}, http.MethodGet, nil, nil, false, true)
		if err != nil {
			return nil, err
		}
		record, err := recordOf(lite, "ipinfo lite response")
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, field := range []string{"ip", "bogon", "asn", "as_name", "as_domain", "country", "country_code", "continent", "continent_code"} {
			if value, ok := record[field]; ok {
				out[field] = value
			}
		}
		if _, ok := out["ip"]; !ok {
			out["ip"] = ip
		}
		if record["bogon"] != true {
			legacy, err := call(e.legacyBaseURL, []string{ip, "json"}, http.MethodGet, nil, nil, false, true)
			if err != nil {
				return nil, err
			}
			if profile, ok := legacy.(map[string]any); ok {
				out["hostname"] = profile["hostname"]
			}
		}
		return out, nil
	case "get_current_ip_info", "get_ip_info_by_ip":
		ip := "me"
		if action == "get_ip_info_by_ip" {
			var err error
			ip, err = requireIP()
			if err != nil {
				return nil, err
			}
		}
		return ipinfoIOComprehensive(ctx, e, ip, apiKey)
	case "get_geo_by_ip":
		ip, err := requireIP()
		if err != nil {
			return nil, err
		}
		payload, err := call(e.lookupBaseURL, []string{ip, "geo"}, http.MethodGet, nil, nil, false, true)
		if err != nil {
			return nil, err
		}
		record, err := recordOf(payload, "ipinfo geo response")
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, field := range []string{"city", "region", "region_code", "country", "country_code", "continent", "latitude", "longitude", "postal", "timezone"} {
			if value, ok := record[field]; ok {
				out[field] = value
			}
		}
		return out, nil
	case "get_company_info", "get_carrier_info", "get_privacy_details", "get_abuse_contact":
		ip, err := requireIP()
		if err != nil {
			return nil, err
		}
		payload, err := call(e.legacyBaseURL, []string{ip, "json"}, http.MethodGet, nil, nil, false, true)
		if err != nil {
			return nil, err
		}
		record, err := recordOf(payload, "ipinfo legacy response")
		if err != nil {
			return nil, err
		}
		switch action {
		case "get_company_info":
			company, _ := record["company"].(map[string]any)
			if company == nil {
				return map[string]any{}, nil
			}
			out := map[string]any{}
			for _, field := range []string{"name", "domain", "type"} {
				if value, ok := company[field]; ok {
					out[field] = value
				}
			}
			return out, nil
		case "get_carrier_info":
			carrier, _ := record["carrier"].(map[string]any)
			out := map[string]any{}
			if carrier != nil {
				for _, field := range []string{"name", "mcc", "mnc"} {
					if value, ok := carrier[field]; ok {
						out[field] = value
					}
				}
			}
			return map[string]any{"carrier": out}, nil
		case "get_privacy_details":
			privacy, _ := record["privacy"].(map[string]any)
			if privacy == nil {
				return map[string]any{}, nil
			}
			out := map[string]any{}
			for _, field := range []string{"vpn", "proxy", "tor", "hosting"} {
				if value, ok := privacy[field]; ok {
					out[field] = value
				}
			}
			return out, nil
		default:
			abuse, _ := record["abuse"].(map[string]any)
			out := map[string]any{}
			if abuse != nil {
				for _, field := range []string{"address", "email", "phone"} {
					if value, ok := abuse[field]; ok {
						out[field] = value
					}
				}
			}
			return map[string]any{"abuse": out}, nil
		}
	case "get_lite_field_by_ip":
		ip, err := requireIP()
		if err != nil {
			return nil, err
		}
		field, err := requireField()
		if err != nil {
			return nil, err
		}
		value, err := call(e.liteBaseURL, []string{ip, field}, http.MethodGet, nil, nil, false, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"value": value}, nil
	case "get_core_field_by_me", "get_plus_field_by_me":
		field, err := requireField()
		if err != nil {
			return nil, err
		}
		plus := action == "get_plus_field_by_me"
		if !plus && field == "hostname" {
			value, err := call(e.legacyBaseURL, []string{"me", "hostname"}, http.MethodGet, nil, nil, false, false)
			if err != nil {
				return nil, err
			}
			return map[string]any{"value": value}, nil
		}
		segments := append([]string{"me"}, strings.Split(field, "/")...)
		value, err := call(e.lookupBaseURL, segments, http.MethodGet, nil, nil, false, false)
		if err != nil {
			return nil, err
		}
		objects, numbers, booleans := ipinfoIOCoreObjectFields, ipinfoIOCoreNumberFields, ipinfoIOCoreBooleanFields
		if plus {
			objects, numbers, booleans = ipinfoIOPlusObjectFields, ipinfoIOPlusNumberFields, ipinfoIOPlusBooleanFields
		}
		if text, ok := value.(string); ok {
			if objects[field] {
				var parsed any
				if err := json.Unmarshal([]byte(text), &parsed); err == nil {
					value = parsed
				}
			} else if numbers[field] {
				parsed, err := strconv.ParseFloat(text, 64)
				if err != nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "ipinfo field %s did not return a numeric value.", field)
				}
				value = parsed
			} else if booleans[field] {
				if text != "true" && text != "false" {
					return nil, contract.Errorf(contract.ErrProviderRequest, "ipinfo field %s did not return a boolean value.", field)
				}
				value = text == "true"
			}
		}
		return map[string]any{"value": value}, nil
	case "batch_lookup":
		ips, err := stringArray("ips")
		if err != nil {
			return nil, err
		}
		query := map[string]string{}
		if filter, ok := input["filter"].(bool); ok && filter {
			query["filter"] = "1"
		}
		payload, err := call(e.legacyBaseURL, []string{"batch"}, http.MethodPost, ips, query, false, true)
		if err != nil {
			return nil, err
		}
		return recordOf(payload, "ipinfo batch response")
	case "batch_lite_lookup":
		queries, err := stringArray("queries")
		if err != nil {
			return nil, err
		}
		payload, err := call(e.batchLiteBaseURL, []string{"batch", "lite"}, http.MethodPost, queries, nil, false, true)
		if err != nil {
			return nil, err
		}
		return recordOf(payload, "ipinfo lite batch response")
	case "map_ips":
		ips, err := stringArray("ipAddresses")
		if err != nil {
			return nil, err
		}
		payload, err := call(e.legacyBaseURL, []string{"tools", "map"}, http.MethodPost, ips, map[string]string{"cli": "1"}, false, true)
		if err != nil {
			return nil, err
		}
		record, err := recordOf(payload, "ipinfo map response")
		if err != nil {
			return nil, err
		}
		status := providers.ProviderStringOrEmpty(record["status"])
		reportURL := providers.ProviderStringOrEmpty(record["reportUrl"])
		if status == "" || reportURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ipinfo map response is missing required fields.")
		}
		return map[string]any{"status": status, "reportUrl": reportURL}, nil
	case "get_token_info":
		payload, err := call(e.legacyBaseURL, []string{"me"}, http.MethodGet, nil, nil, true, true)
		if err != nil {
			return nil, err
		}
		return recordOf(payload, "ipinfo token response")
	default:
		if field, ok := ipinfoIOLegacyTextFields[action]; ok {
			ip := "me"
			if strings.HasSuffix(action, "_by_ip") {
				var err error
				ip, err = requireIP()
				if err != nil {
					return nil, err
				}
			}
			value, err := call(e.legacyBaseURL, []string{ip, field}, http.MethodGet, nil, nil, false, false)
			if err != nil {
				return nil, err
			}
			return map[string]any{field: value}, nil
		}
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func ipinfoIOComprehensive(ctx context.Context, e *ipinfoIOExecutor, ip, apiKey string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.legacyBaseURL, "/") + "/" + providers.JSEncode(ip) + "/json",
		Headers: map[string]string{"authorization": "Bearer " + apiKey},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := ipinfoIOErrorMessage(raw)
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, err := providers.ProviderJSONObject(raw, "ipinfo legacy response")
	if err != nil {
		return nil, err
	}
	asn, _ := record["asn"].(map[string]any)
	if asnID := providers.ProviderStringOrEmpty(asn["asn"]); asnID != "" {
		asnRaw, asnStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     strings.TrimRight(e.legacyBaseURL, "/") + "/" + providers.JSEncode(asnID) + "/json",
			Headers: map[string]string{"authorization": "Bearer " + apiKey},
		})
		if err != nil {
			return nil, err
		}
		if asnStatus >= 200 && asnStatus < 300 {
			if detailed, ok := asnObject(asnRaw); ok {
				detailed["route"] = asn["route"]
				record["asn"] = detailed
			}
		}
	}
	return record, nil
}

func asnObject(raw []byte) (map[string]any, bool) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false
	}
	object, ok := value.(map[string]any)
	return object, ok
}

func ipinfoIOEncodeSegments(segments []string) []string {
	out := make([]string, 0, len(segments))
	for _, segment := range segments {
		out = append(out, providers.JSEncode(segment))
	}
	return out
}

func ipinfoIOErrorMessage(raw []byte) string {
	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, key := range []string{"error", "message", "detail", "error_message"} {
				if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
					return text
				}
			}
		}
	}
	return strings.TrimSpace(string(raw))
}
