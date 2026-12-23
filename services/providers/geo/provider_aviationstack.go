package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const aviationstackAPIBaseURL = "https://api.aviationstack.com/v1"

// aviationstackExecutor implements the Aviationstack flight, route and
// reference-data search actions.
type aviationstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAviationstackExecutor() *aviationstackExecutor {
	return &aviationstackExecutor{client: http.DefaultClient, baseURL: aviationstackAPIBaseURL}
}

func (e *aviationstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Aviationstack", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aviationstack.search_flights":
		return e.searchFlights(ctx, req.Input, auth, secret)
	case "aviationstack.search_routes":
		return e.searchRoutes(ctx, req.Input, auth, secret)
	case "aviationstack.list_airports":
		return e.listCollection(ctx, req.Input, auth, secret, "/airports", "airports", aviationstackNormalizeAirport)
	case "aviationstack.list_airlines":
		return e.listCollection(ctx, req.Input, auth, secret, "/airlines", "airlines", aviationstackNormalizeAirline)
	case "aviationstack.list_airplanes":
		return e.listCollection(ctx, req.Input, auth, secret, "/airplanes", "airplanes", aviationstackNormalizeAirplane)
	case "aviationstack.list_aircraft_types":
		return e.listCollection(ctx, req.Input, auth, secret, "/aircraft_types", "aircraftTypes", aviationstackNormalizeAircraftType)
	case "aviationstack.list_taxes":
		return e.listCollection(ctx, req.Input, auth, secret, "/taxes", "taxes", aviationstackNormalizeTax)
	case "aviationstack.list_cities":
		return e.listCollection(ctx, req.Input, auth, secret, "/cities", "cities", aviationstackNormalizeCity)
	case "aviationstack.list_countries":
		return e.listCollection(ctx, req.Input, auth, secret, "/countries", "countries", aviationstackNormalizeCountry)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *aviationstackExecutor) searchFlights(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	query := url.Values{}
	if err := aviationstackSetListQuery(query, input); err != nil {
		return nil, err
	}
	for inputName, queryName := range map[string]string{
		"flightDate":   "flight_date",
		"flightStatus": "flight_status",
		"depIata":      "dep_iata",
		"arrIata":      "arr_iata",
		"depIcao":      "dep_icao",
		"arrIcao":      "arr_icao",
		"airlineName":  "airline_name",
		"airlineIata":  "airline_iata",
		"airlineIcao":  "airline_icao",
		"flightNumber": "flight_number",
		"flightIata":   "flight_iata",
		"flightIcao":   "flight_icao",
	} {
		aviationstackSetString(query, input, inputName, queryName)
	}
	for inputName, queryName := range map[string]string{
		"minDelayDep": "min_delay_dep",
		"minDelayArr": "min_delay_arr",
		"maxDelayDep": "max_delay_dep",
		"maxDelayArr": "max_delay_arr",
	} {
		if err := aviationstackSetInt(query, input, inputName, queryName); err != nil {
			return nil, err
		}
	}

	payload, err := e.get(ctx, "/flights", query, auth, secret)
	if err != nil {
		return nil, err
	}
	items, err := aviationstackDataArray(payload)
	if err != nil {
		return nil, err
	}
	pagination, err := aviationstackPagination(payload)
	if err != nil {
		return nil, err
	}
	flights := make([]any, 0, len(items))
	for _, item := range items {
		flights = append(flights, aviationstackNormalizeFlight(item))
	}

	return map[string]any{"flights": flights, "pagination": pagination}, nil
}

func (e *aviationstackExecutor) searchRoutes(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	query := url.Values{}
	if err := aviationstackSetListQuery(query, input); err != nil {
		return nil, err
	}
	for inputName, queryName := range map[string]string{
		"depIata":      "dep_iata",
		"arrIata":      "arr_iata",
		"depIcao":      "dep_icao",
		"arrIcao":      "arr_icao",
		"airlineIata":  "airline_iata",
		"airlineIcao":  "airline_icao",
		"flightNumber": "flight_number",
	} {
		aviationstackSetString(query, input, inputName, queryName)
	}

	payload, err := e.get(ctx, "/routes", query, auth, secret)
	if err != nil {
		return nil, err
	}
	items, err := aviationstackDataArray(payload)
	if err != nil {
		return nil, err
	}
	pagination, err := aviationstackPagination(payload)
	if err != nil {
		return nil, err
	}
	routes := make([]any, 0, len(items))
	for _, item := range items {
		routes = append(routes, aviationstackNormalizeRoute(item))
	}

	return map[string]any{"routes": routes, "pagination": pagination}, nil
}

func (e *aviationstackExecutor) listCollection(
	ctx context.Context,
	input map[string]any,
	auth providers.APIKeyAuth,
	secret, path, outputKey string,
	normalize func(map[string]any) map[string]any,
) (any, error) {
	query := url.Values{}
	if err := aviationstackSetListQuery(query, input); err != nil {
		return nil, err
	}
	aviationstackSetString(query, input, "search", "search")

	payload, err := e.get(ctx, path, query, auth, secret)
	if err != nil {
		return nil, err
	}
	items, err := aviationstackDataArray(payload)
	if err != nil {
		return nil, err
	}
	pagination, err := aviationstackPagination(payload)
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		normalized = append(normalized, normalize(item))
	}

	return map[string]any{outputKey: normalized, "pagination": pagination}, nil
}

func (e *aviationstackExecutor) get(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, secret string) (map[string]any, error) {
	query.Set(auth.QueryName, auth.QueryValue)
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
			return nil, providers.ProviderStatusError(status, "Aviationstack request failed.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Aviationstack returned a non-object JSON response.")
	}
	if status < 200 || status >= 300 {
		return nil, aviationstackRequestError(status, record, secret)
	}
	if errorObject := aviationstackRecord(record["error"]); errorObject != nil {
		errorStatus, ok := aviationstackInteger(errorObject["status"])
		if !ok || errorStatus < 400 {
			errorStatus = http.StatusBadGateway
		}

		return nil, aviationstackRequestError(errorStatus, record, secret)
	}

	return record, nil
}

func aviationstackRequestError(status int, payload map[string]any, secret string) error {
	message := providers.ProviderRedactKey(aviationstackErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("Aviationstack request failed with status %d", status)
	}

	return providers.ProviderStatusError(status, message)
}

func aviationstackErrorMessage(payload map[string]any) string {
	if errorObject := aviationstackRecord(payload["error"]); errorObject != nil {
		if message := aviationstackTrimmedString(errorObject["message"]); message != "" {
			return message
		}
	}

	return aviationstackTrimmedString(payload["message"])
}

func aviationstackDataArray(payload map[string]any) ([]map[string]any, error) {
	items, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aviationstack response is missing data.")
	}
	objects := make([]map[string]any, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aviationstack data[%d] is not an object.", index)
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func aviationstackPagination(payload map[string]any) (map[string]any, error) {
	pagination := aviationstackRecord(payload["pagination"])
	if pagination == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aviationstack response is missing pagination.")
	}
	output := make(map[string]any, 4)
	for _, field := range []string{"limit", "offset", "count", "total"} {
		value, ok := aviationstackInteger(pagination[field])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aviationstack response is missing pagination.%s.", field)
		}
		output[field] = value
	}

	return output, nil
}

func aviationstackSetListQuery(query url.Values, input map[string]any) error {
	if err := aviationstackSetInt(query, input, "limit", "limit"); err != nil {
		return err
	}

	return aviationstackSetInt(query, input, "offset", "offset")
}

func aviationstackSetString(query url.Values, input map[string]any, inputName, queryName string) {
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, inputName)); value != "" {
		query.Set(queryName, value)
	}
}

func aviationstackSetInt(query url.Values, input map[string]any, inputName, queryName string) error {
	value, ok, err := providers.ProviderOptionalInt(input, inputName)
	if err != nil {
		return err
	}
	if ok {
		query.Set(queryName, strconv.Itoa(value))
	}

	return nil
}

func aviationstackNormalizeFlight(input map[string]any) map[string]any {
	var aircraft any
	if object := aviationstackRecord(input["aircraft"]); object != nil {
		aircraft = aviationstackNormalizeAircraftSummary(object)
	}
	var live any
	if object := aviationstackRecord(input["live"]); object != nil {
		live = aviationstackNormalizeLivePosition(object)
	}

	return map[string]any{
		"flightDate":   aviationstackStringOrNil(input["flight_date"]),
		"flightStatus": aviationstackStringOrNil(input["flight_status"]),
		"departure":    aviationstackNormalizeAirportEndpoint(aviationstackRecord(input["departure"])),
		"arrival":      aviationstackNormalizeAirportEndpoint(aviationstackRecord(input["arrival"])),
		"airline":      aviationstackNormalizeAirlineSummary(aviationstackRecord(input["airline"])),
		"flight":       aviationstackNormalizeFlightNumber(aviationstackRecord(input["flight"])),
		"aircraft":     aircraft,
		"live":         live,
		"raw":          input,
	}
}

func aviationstackNormalizeAirportEndpoint(input map[string]any) map[string]any {
	return map[string]any{
		"airport":         aviationstackStringOrNil(input["airport"]),
		"timezone":        aviationstackStringOrNil(input["timezone"]),
		"iata":            aviationstackStringOrNil(input["iata"]),
		"icao":            aviationstackStringOrNil(input["icao"]),
		"terminal":        aviationstackStringOrNil(input["terminal"]),
		"gate":            aviationstackStringOrNil(input["gate"]),
		"baggage":         aviationstackStringOrNil(input["baggage"]),
		"delay":           aviationstackIntegerOrNil(input["delay"]),
		"scheduled":       aviationstackStringOrNil(input["scheduled"]),
		"estimated":       aviationstackStringOrNil(input["estimated"]),
		"actual":          aviationstackStringOrNil(input["actual"]),
		"estimatedRunway": aviationstackStringOrNil(input["estimated_runway"]),
		"actualRunway":    aviationstackStringOrNil(input["actual_runway"]),
	}
}

func aviationstackNormalizeAirlineSummary(input map[string]any) map[string]any {
	return map[string]any{
		"name": aviationstackStringOrNil(input["name"]),
		"iata": aviationstackStringOrNil(input["iata"]),
		"icao": aviationstackStringOrNil(input["icao"]),
	}
}

func aviationstackNormalizeFlightNumber(input map[string]any) map[string]any {
	var codeshared any
	if object := aviationstackRecord(input["codeshared"]); object != nil {
		codeshared = object
	}

	return map[string]any{
		"number":     aviationstackStringOrNil(input["number"]),
		"iata":       aviationstackStringOrNil(input["iata"]),
		"icao":       aviationstackStringOrNil(input["icao"]),
		"codeshared": codeshared,
	}
}

func aviationstackNormalizeAircraftSummary(input map[string]any) map[string]any {
	return map[string]any{
		"registration": aviationstackStringOrNil(input["registration"]),
		"iata":         aviationstackStringOrNil(input["iata"]),
		"icao":         aviationstackStringOrNil(input["icao"]),
		"icao24":       aviationstackStringOrNil(input["icao24"]),
	}
}

func aviationstackNormalizeLivePosition(input map[string]any) map[string]any {
	var isGround any
	if value, ok := input["is_ground"].(bool); ok {
		isGround = value
	}

	return map[string]any{
		"updated":         aviationstackStringOrNil(input["updated"]),
		"latitude":        aviationstackNumberOrNil(input["latitude"]),
		"longitude":       aviationstackNumberOrNil(input["longitude"]),
		"altitude":        aviationstackNumberOrNil(input["altitude"]),
		"direction":       aviationstackNumberOrNil(input["direction"]),
		"speedHorizontal": aviationstackNumberOrNil(input["speed_horizontal"]),
		"speedVertical":   aviationstackNumberOrNil(input["speed_vertical"]),
		"isGround":        isGround,
	}
}

func aviationstackNormalizeRoute(input map[string]any) map[string]any {
	return map[string]any{
		"departureAirport": aviationstackStringOrNil(input["departure_airport"]),
		"departureIata":    aviationstackStringOrNil(input["departure_iata"]),
		"departureIcao":    aviationstackStringOrNil(input["departure_icao"]),
		"arrivalAirport":   aviationstackStringOrNil(input["arrival_airport"]),
		"arrivalIata":      aviationstackStringOrNil(input["arrival_iata"]),
		"arrivalIcao":      aviationstackStringOrNil(input["arrival_icao"]),
		"airlineName":      aviationstackStringOrNil(input["airline_name"]),
		"airlineIata":      aviationstackStringOrNil(input["airline_iata"]),
		"airlineIcao":      aviationstackStringOrNil(input["airline_icao"]),
		"flightNumber":     aviationstackStringOrNil(input["flight_number"]),
		"raw":              input,
	}
}

func aviationstackNormalizeAirport(input map[string]any) map[string]any {
	return map[string]any{
		"id":           aviationstackStringOrNil(input["id"]),
		"name":         aviationstackStringOrNil(input["airport_name"]),
		"iataCode":     aviationstackStringOrNil(input["iata_code"]),
		"icaoCode":     aviationstackStringOrNil(input["icao_code"]),
		"latitude":     aviationstackNumberOrNil(input["latitude"]),
		"longitude":    aviationstackNumberOrNil(input["longitude"]),
		"timezone":     aviationstackStringOrNil(input["timezone"]),
		"gmt":          aviationstackStringOrNil(input["gmt"]),
		"countryName":  aviationstackStringOrNil(input["country_name"]),
		"countryIso2":  aviationstackStringOrNil(input["country_iso2"]),
		"cityIataCode": aviationstackStringOrNil(input["city_iata_code"]),
		"raw":          input,
	}
}

func aviationstackNormalizeAirline(input map[string]any) map[string]any {
	return map[string]any{
		"id":          aviationstackStringOrNil(input["id"]),
		"name":        aviationstackStringOrNil(input["airline_name"]),
		"iataCode":    aviationstackStringOrNil(input["iata_code"]),
		"icaoCode":    aviationstackStringOrNil(input["icao_code"]),
		"callsign":    aviationstackStringOrNil(input["callsign"]),
		"countryName": aviationstackStringOrNil(input["country_name"]),
		"status":      aviationstackStringOrNil(input["status"]),
		"raw":         input,
	}
}

func aviationstackNormalizeAirplane(input map[string]any) map[string]any {
	return map[string]any{
		"id":                 aviationstackStringOrNil(input["id"]),
		"registrationNumber": aviationstackStringOrNil(input["registration_number"]),
		"productionLine":     aviationstackStringOrNil(input["production_line"]),
		"modelName":          aviationstackStringOrNil(input["model_name"]),
		"modelCode":          aviationstackStringOrNil(input["model_code"]),
		"planeStatus":        aviationstackStringOrNil(input["plane_status"]),
		"airlineIataCode":    aviationstackStringOrNil(input["airline_iata_code"]),
		"airlineIcaoCode":    aviationstackStringOrNil(input["airline_icao_code"]),
		"iataType":           aviationstackStringOrNil(input["iata_type"]),
		"raw":                input,
	}
}

func aviationstackNormalizeAircraftType(input map[string]any) map[string]any {
	return map[string]any{
		"id":           aviationstackStringOrNil(input["id"]),
		"iataCode":     aviationstackStringOrNil(input["iata_code"]),
		"aircraftName": aviationstackStringOrNil(input["aircraft_name"]),
		"planeTypeId":  aviationstackStringOrNil(input["plane_type_id"]),
		"raw":          input,
	}
}

func aviationstackNormalizeTax(input map[string]any) map[string]any {
	return map[string]any{
		"id":       aviationstackStringOrNil(input["id"]),
		"taxId":    aviationstackStringOrNil(input["tax_id"]),
		"taxName":  aviationstackStringOrNil(input["tax_name"]),
		"iataCode": aviationstackStringOrNil(input["iata_code"]),
		"raw":      input,
	}
}

func aviationstackNormalizeCity(input map[string]any) map[string]any {
	return map[string]any{
		"id":          aviationstackStringOrNil(input["id"]),
		"cityId":      aviationstackStringOrNil(input["city_id"]),
		"name":        aviationstackStringOrNil(input["city_name"]),
		"iataCode":    aviationstackStringOrNil(input["iata_code"]),
		"countryIso2": aviationstackStringOrNil(input["country_iso2"]),
		"latitude":    aviationstackNumberOrNil(input["latitude"]),
		"longitude":   aviationstackNumberOrNil(input["longitude"]),
		"timezone":    aviationstackStringOrNil(input["timezone"]),
		"gmt":         aviationstackStringOrNil(input["gmt"]),
		"raw":         input,
	}
}

func aviationstackNormalizeCountry(input map[string]any) map[string]any {
	return map[string]any{
		"id":           aviationstackStringOrNil(input["id"]),
		"countryId":    aviationstackStringOrNil(input["country_id"]),
		"name":         aviationstackStringOrNil(input["country_name"]),
		"iso2":         aviationstackStringOrNil(input["country_iso2"]),
		"iso3":         aviationstackStringOrNil(input["country_iso3"]),
		"continent":    aviationstackStringOrNil(input["continent"]),
		"capital":      aviationstackStringOrNil(input["capital"]),
		"currencyCode": aviationstackStringOrNil(input["currency_code"]),
		"currencyName": aviationstackStringOrNil(input["currency_name"]),
		"phonePrefix":  aviationstackStringOrNil(input["phone_prefix"]),
		"population":   aviationstackStringOrNil(input["population"]),
		"raw":          input,
	}
}

func aviationstackStringOrNil(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func aviationstackTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func aviationstackInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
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
	}

	return 0, false
}

func aviationstackIntegerOrNil(value any) any {
	if integer, ok := aviationstackInteger(value); ok {
		return integer
	}

	return nil
}

func aviationstackNumberOrNil(value any) any {
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err == nil {
			return parsed
		}
	}

	return nil
}

func aviationstackRecord(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

// aviationstackProxy forwards caller requests to Aviationstack with the
// Connection's key as the access_key query parameter.
type aviationstackProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAviationstackProxy() *aviationstackProxy {
	return &aviationstackProxy{
		baseURL: aviationstackAPIBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *aviationstackProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Aviationstack")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("access_key", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Aviationstack Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
