package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	chengxinAPIBaseURL            = "https://wx.17u.cn/skills/gateway/api/v1/gateway"
	chengxinAPIVersion            = "0.9.0"
	chengxinRequestTimeout        = 20 * time.Second
	chengxinChannel               = "webchat"
	chengxinSurface               = "webchat"
	chengxinGroupDescriptionField = "__chengxinGroupDescription"
)

var chengxinPathByAction = map[string]string{
	"search_flights":     "/flightResource",
	"search_trains":      "/trainResource",
	"search_hotels":      "/hotelResource",
	"search_attractions": "/sceneryResource",
	"search_travel":      "/travelResource",
	"search_transport":   "/trafficResource",
	"search_buses":       "/busResource",
}

// chengxinExecutor implements the Tongcheng Chengxin travel search actions.
type chengxinExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChengxinExecutor() *chengxinExecutor {
	return &chengxinExecutor{client: http.DefaultClient, baseURL: chengxinAPIBaseURL}
}

func (e *chengxinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name, ok := chengxinActionName(req.ActionID)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	body, err := chengxinBody(name, req.Input)
	if err != nil {
		return nil, err
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tongcheng Chengxin", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := chengxinValidateKeyFormat(secret); err != nil {
		return nil, err
	}
	data, err := e.request(ctx, auth, secret, chengxinPathByAction[name], body)
	if err != nil {
		return nil, err
	}

	return chengxinNormalize(name, data)
}

func chengxinActionName(actionID string) (string, bool) {
	if !strings.HasPrefix(actionID, "chengxin.") {
		return "", false
	}
	name := strings.TrimPrefix(actionID, "chengxin.")
	_, ok := chengxinPathByAction[name]

	return name, ok
}

func chengxinValidateKeyFormat(apiKey string) error {
	for _, char := range apiKey {
		if char < 32 || char == 127 {
			return contract.Errorf(contract.ErrCredentialInvalid, "Chengxin API key has an invalid format")
		}
	}
	if len(apiKey) > 4096 {
		return contract.Errorf(contract.ErrCredentialInvalid, "Chengxin API key has an invalid format")
	}

	return nil
}

func chengxinBody(name string, input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	fields := map[string][]string{
		"search_flights":     {"departure", "destination", "flightNumber"},
		"search_trains":      {"departure", "destination", "departureStation", "arrivalStation", "trainNumber"},
		"search_buses":       {"departure", "destination", "departureStation", "arrivalStation"},
		"search_hotels":      {"destination"},
		"search_attractions": {"destination"},
		"search_travel":      {"departure", "destination"},
		"search_transport":   {"departure", "destination"},
	}[name]
	for _, field := range fields {
		if err := chengxinSetOptionalString(body, input, field); err != nil {
			return nil, err
		}
	}
	if err := chengxinSetOptionalString(body, input, "extra"); err != nil {
		return nil, err
	}

	switch name {
	case "search_flights":
		lowPrice := false
		lowPriceProvided := false
		if raw, present := input["lowPrice"]; present {
			value, ok := raw.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "lowPrice must be a boolean.")
			}
			lowPrice = value
			lowPriceProvided = true
		}
		body["lowPrice"] = lowPrice
		if _, ok := body["flightNumber"]; !ok {
			_, hasDeparture := body["departure"]
			_, hasDestination := body["destination"]
			if !hasDeparture || (!hasDestination && !lowPriceProvided) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "flightNumber, departure with destination, or departure with lowPrice is required.")
			}
		}
	case "search_trains":
		if !chengxinHasAnyPair(body, []string{"departure", "destination"}, []string{"departureStation", "arrivalStation"}) {
			if _, ok := body["trainNumber"]; !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "departure with destination, departureStation with arrivalStation, or trainNumber is required.")
			}
		}
	case "search_buses":
		if !chengxinHasAnyPair(body, []string{"departure", "destination"}, []string{"departureStation", "arrivalStation"}) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "departure with destination, or departureStation with arrivalStation is required.")
		}
	case "search_hotels", "search_attractions", "search_travel":
		if _, ok := body["destination"]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "destination is required.")
		}
	case "search_transport":
		if err := chengxinRequireFields(body, "departure", "destination"); err != nil {
			return nil, err
		}
	}

	return body, nil
}

func chengxinSetOptionalString(body, input map[string]any, field string) error {
	raw, present := input[field]
	if !present || raw == nil {
		return nil
	}
	text, ok := raw.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	body[field] = text

	return nil
}

func chengxinHasAnyPair(body map[string]any, pairs ...[]string) bool {
	for _, pair := range pairs {
		if _, first := body[pair[0]]; !first {
			continue
		}
		if _, second := body[pair[1]]; second {
			return true
		}
	}

	return false
}

func chengxinRequireFields(body map[string]any, fields ...string) error {
	for _, field := range fields {
		if _, ok := body[field]; !ok {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}

	return nil
}

func (e *chengxinExecutor) request(ctx context.Context, auth providers.APIKeyAuth, apiKey, path string, body map[string]any) (map[string]any, error) {
	payload := make(map[string]any, len(body)+3)
	for key, value := range body {
		payload[key] = value
	}
	payload["channel"] = chengxinChannel
	payload["surface"] = chengxinSurface
	payload["version"] = chengxinAPIVersion

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Body:   payload,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json, text/plain, */*",
			"origin":        "https://www.ly.com",
			"referer":       "https://www.ly.com/",
		},
		Timeout: chengxinRequestTimeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	value, payloadErr := chengxinPayload(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(chengxinEnvelopeError(status, chengxinCode(value), chengxinMessage(value)), apiKey)
	}
	if payloadErr != nil {
		return nil, providers.ProviderRedactError(payloadErr, apiKey)
	}

	data, err := chengxinUnwrap(value)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return data, nil
}

func chengxinPayload(raw []byte, status int) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		if status < 200 || status >= 300 {
			return nil, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongcheng Chengxin returned invalid JSON.")
	}

	return value, nil
}

func chengxinUnwrap(payload any) (map[string]any, error) {
	current, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tongcheng Chengxin returned an empty response.")
	}

	unwrappedSuccessfulEnvelope := false
	for range 4 {
		code, hasCode := chengxinCodeValue(current)
		if !hasCode {
			if unwrappedSuccessfulEnvelope {
				return current, nil
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongcheng Chengxin response did not include a result code.")
		}
		if code == "1" {
			return map[string]any{}, nil
		}
		if code != "0" {
			return nil, chengxinEnvelopeError(chengxinNumericStatus(code), code, chengxinMessage(current))
		}
		unwrappedSuccessfulEnvelope = true
		next, ok := current["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tongcheng Chengxin success response did not include object data.")
		}
		current = next
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Tongcheng Chengxin response envelope is nested too deeply.")
}

func chengxinCode(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	code, _ := chengxinCodeValue(record)

	return code
}

func chengxinCodeValue(record map[string]any) (string, bool) {
	switch typed := record["code"].(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case json.Number:
		return typed.String(), true
	default:
		return "", false
	}
}

func chengxinMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "msg"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func chengxinNumericStatus(code string) int {
	status, err := strconv.Atoi(code)
	if err != nil || status < 100 || status > 599 {
		return http.StatusBadGateway
	}

	return status
}

func chengxinEnvelopeError(status int, code, message string) error {
	if message == "" {
		if code != "" {
			message = fmt.Sprintf("Tongcheng Chengxin request failed with code %s", code)
		} else {
			message = fmt.Sprintf("Tongcheng Chengxin request failed with status %d", status)
		}
	}
	switch {
	case status == http.StatusTooManyRequests || code == "429":
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden || code == "3" || code == "401" || code == "403":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func chengxinNormalize(name string, data map[string]any) (any, error) {
	answer := chengxinText(data["answer"])
	switch name {
	case "search_flights":
		return map[string]any{
			"answer":                answer,
			"flights":               chengxinFlights(data),
			"supplementalTransport": chengxinSupplementalTransport(data),
		}, nil
	case "search_trains":
		return map[string]any{
			"answer": answer,
			"trains": chengxinNormalizedRecords(data, "trainDataList", "trainList", chengxinTrain),
		}, nil
	case "search_buses":
		return map[string]any{
			"answer": answer,
			"buses":  chengxinNormalizedRecords(data, "busDataList", "busList", chengxinBus),
		}, nil
	case "search_hotels":
		return map[string]any{
			"answer": answer,
			"hotels": chengxinNormalizedRecords(data, "hotelDataList", "hotelList", chengxinHotel),
		}, nil
	case "search_attractions":
		return map[string]any{
			"answer":      answer,
			"attractions": chengxinNormalizedRecords(data, "sceneryDataList", "sceneryList", chengxinScenery),
		}, nil
	case "search_transport":
		return map[string]any{
			"answer":                answer,
			"flights":               chengxinFlights(data),
			"trains":                chengxinNormalizedRecords(data, "trainDataList", "trainList", chengxinTrain),
			"buses":                 chengxinNormalizedRecords(data, "busDataList", "busList", chengxinBus),
			"supplementalTransport": chengxinSupplementalTransport(data),
			"transitRoutes":         chengxinTransitRoutes(data["transitRoute"]),
		}, nil
	case "search_travel":
		return map[string]any{
			"answer":                answer,
			"flights":               chengxinFlights(data),
			"trains":                chengxinNormalizedRecords(data, "trainDataList", "trainList", chengxinTrain),
			"buses":                 chengxinNormalizedRecords(data, "busDataList", "busList", chengxinBus),
			"supplementalTransport": chengxinSupplementalTransport(data),
			"hotels":                chengxinNormalizedRecords(data, "hotelDataList", "hotelList", chengxinHotel),
			"attractions":           chengxinNormalizedRecords(data, "sceneryDataList", "sceneryList", chengxinScenery),
			"products":              chengxinNormalizedRecords(data, "tripDataList", "tripList", chengxinTravelProduct),
			"plans":                 chengxinPlans(data),
			"articles":              chengxinNormalizedRecords(data, "ugcDataList", "ugcList", chengxinArticle),
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action chengxin.%s is not supported.", name)
	}
}

func chengxinNormalizedRecords(data map[string]any, dataListKey, listKey string, normalize func(map[string]any) map[string]any) []any {
	out := []any{}
	for _, record := range chengxinResourceRecords(data, dataListKey, listKey) {
		out = append(out, normalize(record))
	}

	return out
}

func chengxinResourceRecords(data map[string]any, dataListKey, listKey string) []map[string]any {
	records := []map[string]any{}
	for _, groupValue := range chengxinArray(data[dataListKey]) {
		group, ok := groupValue.(map[string]any)
		if !ok {
			continue
		}
		description := chengxinText(group["desc"])
		for _, item := range chengxinArray(group[listKey]) {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			combined := make(map[string]any, len(record)+1)
			for key, value := range record {
				combined[key] = value
			}
			combined[chengxinGroupDescriptionField] = description
			records = append(records, combined)
		}
	}

	return records
}

func chengxinPlans(data map[string]any) []any {
	plans := []any{}
	for _, value := range chengxinArray(data["tripPlanDataList"]) {
		if record, ok := value.(map[string]any); ok {
			plans = append(plans, record)
		}
	}

	return plans
}

func chengxinFlights(data map[string]any) []any {
	flights := []any{}
	for index, groupValue := range chengxinArray(data["flightDataList"]) {
		group, ok := groupValue.(map[string]any)
		if !ok {
			continue
		}
		description := chengxinText(group["desc"])
		for _, item := range chengxinArray(group["flightList"]) {
			if record, ok := item.(map[string]any); ok {
				flights = append(flights, chengxinFlight(record, index, description))
			}
		}
	}

	return flights
}

func chengxinSupplementalTransport(data map[string]any) []any {
	segments := []any{}
	for index, groupValue := range chengxinArray(data["flightDataList"]) {
		group, ok := groupValue.(map[string]any)
		if !ok {
			continue
		}
		segments = chengxinPushSupplemental(segments, group, index, chengxinText(group["desc"]))
	}

	return segments
}

func chengxinPushSupplemental(target []any, container map[string]any, groupIndex int, groupDescription any) []any {
	before := len(target)
	target = chengxinAppendSupplemental(target, container["supplementDepartTrafficList"], "to_departure_airport", groupIndex, groupDescription)
	hasCurrentDeparture := len(target) > before

	before = len(target)
	target = chengxinAppendSupplemental(target, container["supplementDestTrafficList"], "from_arrival_airport", groupIndex, groupDescription)
	hasCurrentDestination := len(target) > before

	legacyDirection := chengxinLegacySupplementDirection(container["supplementTrafficType"])
	if (legacyDirection == "to_departure_airport" && hasCurrentDeparture) ||
		(legacyDirection == "from_arrival_airport" && hasCurrentDestination) ||
		(legacyDirection == "" && (hasCurrentDeparture || hasCurrentDestination)) {
		return target
	}

	return chengxinAppendSupplemental(target, container["supplementTrafficList"], legacyDirection, groupIndex, groupDescription)
}

func chengxinAppendSupplemental(target []any, value any, direction string, groupIndex int, groupDescription any) []any {
	for _, item := range chengxinArray(value) {
		if record, ok := item.(map[string]any); ok {
			target = append(target, chengxinSupplementalTransportRecord(record, direction, groupIndex, groupDescription))
		}
	}

	return target
}

func chengxinLegacySupplementDirection(value any) string {
	text, _ := chengxinString(value)
	switch text {
	case "pre":
		return "to_departure_airport"
	case "suffix":
		return "from_arrival_airport"
	default:
		return ""
	}
}

func chengxinFlight(record map[string]any, groupIndex int, groupDescription any) map[string]any {
	return map[string]any{
		"groupIndex":        groupIndex,
		"groupDescription":  groupDescription,
		"flightNumber":      chengxinText(chengxinPick(record, "flightNo", "flightNumber")),
		"departureName":     chengxinText(chengxinPick(record, "depName", "departureName")),
		"arrivalName":       chengxinText(chengxinPick(record, "arrName", "arrivalName")),
		"week":              chengxinText(record["week"]),
		"airline":           chengxinText(chengxinPick(record, "airlineName", "airline")),
		"departureAirport":  chengxinText(chengxinPick(record, "depAirportName", "departureAirport")),
		"departureTerminal": chengxinText(chengxinPick(record, "depAirportTerminal", "departureTerminal")),
		"arrivalAirport":    chengxinText(chengxinPick(record, "arrAirportName", "arrivalAirport")),
		"arrivalTerminal":   chengxinText(chengxinPick(record, "arrAirportTerminal", "arrivalTerminal")),
		"departureDate":     chengxinText(chengxinPick(record, "depDate", "departureDate")),
		"departureTime":     chengxinText(chengxinPick(record, "depTime", "departureTime")),
		"arrivalDate":       chengxinText(chengxinPick(record, "arrDate", "arrivalDate")),
		"arrivalTime":       chengxinText(chengxinPick(record, "arrTime", "arrivalTime")),
		"duration":          chengxinText(chengxinPick(record, "runTime", "duration")),
		"price":             chengxinText(record["price"]),
		"discount":          chengxinText(record["discount"]),
		"originalPrice":     chengxinText(chengxinPick(record, "originPrice", "originalPrice")),
		"tripType":          chengxinText(record["tripType"]),
		"segments":          chengxinTransferSegments(record["segmentList"]),
		"transfers":         chengxinTransferInfo(record["transferInfoList"]),
		"bookingUrl":        chengxinBookingURL(record),
	}
}

func chengxinTrain(record map[string]any) map[string]any {
	tickets := chengxinTickets(record["ticketList"])

	return map[string]any{
		"groupDescription": chengxinText(record[chengxinGroupDescriptionField]),
		"trainNumber":      chengxinText(chengxinPick(record, "trainNo", "trafficNo", "trainNumber")),
		"trainType":        chengxinText(chengxinPick(record, "trainType", "segmentType")),
		"departureStation": chengxinText(chengxinPick(record, "depStationName", "departureStation")),
		"arrivalStation":   chengxinText(chengxinPick(record, "arrStationName", "arrivalStation")),
		"departureDate":    chengxinText(chengxinPick(record, "depDate", "departureDate")),
		"departureTime":    chengxinText(chengxinPick(record, "depTime", "departureTime")),
		"arrivalDate":      chengxinText(chengxinPick(record, "arrDate", "arrivalDate")),
		"arrivalTime":      chengxinText(chengxinPick(record, "arrTime", "arrivalTime")),
		"duration":         chengxinText(chengxinPick(record, "runTime", "duration")),
		"price":            chengxinText(chengxinPickWith(record, chengxinLowestTicketPrice(tickets), "price")),
		"tickets":          tickets,
		"tripType":         chengxinText(record["tripType"]),
		"segments":         chengxinTransferSegments(record["segmentList"]),
		"transfers":        chengxinTransferInfo(record["transferInfoList"]),
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinSupplementalTransportRecord(record map[string]any, direction string, groupIndex int, groupDescription any) map[string]any {
	tickets := chengxinTickets(record["ticketList"])
	var normalizedDirection any
	if direction != "" {
		normalizedDirection = direction
	}

	return map[string]any{
		"groupIndex":       groupIndex,
		"groupDescription": groupDescription,
		"direction":        normalizedDirection,
		"type":             chengxinText(chengxinPick(record, "segmentType", "type")),
		"number":           chengxinText(chengxinPick(record, "trafficNo", "trainNo", "coachNo")),
		"departureStation": chengxinText(chengxinPick(record, "depStationName", "departureStation")),
		"arrivalStation":   chengxinText(chengxinPick(record, "arrStationName", "arrivalStation")),
		"departureDate":    chengxinText(chengxinPick(record, "depDate", "departureDate")),
		"departureTime":    chengxinText(chengxinPick(record, "depTime", "departureTime")),
		"arrivalDate":      chengxinText(chengxinPick(record, "arrDate", "arrivalDate")),
		"arrivalTime":      chengxinText(chengxinPick(record, "arrTime", "arrivalTime")),
		"duration":         chengxinText(chengxinPick(record, "runTime", "duration")),
		"price":            chengxinText(chengxinPickWith(record, chengxinLowestTicketPrice(tickets), "price")),
		"tickets":          tickets,
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinTickets(value any) []any {
	tickets := []any{}
	for _, item := range chengxinArray(value) {
		ticket, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tickets = append(tickets, map[string]any{
			"type":      chengxinText(chengxinPick(ticket, "ticketType", "type")),
			"price":     chengxinText(chengxinPick(ticket, "ticketPrice", "price")),
			"remaining": chengxinText(chengxinPick(ticket, "ticketLeft", "remaining")),
		})
	}

	return tickets
}

func chengxinLowestTicketPrice(tickets []any) any {
	var lowest float64
	var lowestPrice any
	for _, item := range tickets {
		ticket, ok := item.(map[string]any)
		if !ok {
			continue
		}
		price := ticket["price"]
		value, ok := chengxinNumeric(price)
		if !ok {
			continue
		}
		if lowestPrice == nil || value < lowest {
			lowest, lowestPrice = value, price
		}
	}
	if lowestPrice != nil {
		return lowestPrice
	}
	if len(tickets) > 0 {
		ticket, _ := tickets[0].(map[string]any)
		return ticket["price"]
	}

	return nil
}

func chengxinTransferSegments(value any) []any {
	segments := []any{}
	for _, item := range chengxinArray(value) {
		segment, ok := item.(map[string]any)
		if !ok {
			continue
		}
		segments = append(segments, map[string]any{
			"type":              chengxinText(segment["segmentType"]),
			"number":            chengxinText(chengxinPick(segment, "trafficNo", "trainCode", "flightNo")),
			"departureStation":  chengxinText(segment["depStationName"]),
			"departureTerminal": chengxinText(segment["depAirportTerminal"]),
			"arrivalStation":    chengxinText(segment["arrStationName"]),
			"arrivalTerminal":   chengxinText(segment["arrAirportTerminal"]),
			"departureDate":     chengxinText(segment["depDate"]),
			"departureTime":     chengxinText(segment["depTime"]),
			"arrivalDate":       chengxinText(segment["arrDate"]),
			"arrivalTime":       chengxinText(segment["arrTime"]),
			"durationMinutes":   chengxinInteger(segment["runTimeMinutes"]),
			"seat":              chengxinText(segment["seatName"]),
			"price":             chengxinText(segment["price"]),
		})
	}

	return segments
}

func chengxinTransferInfo(value any) []any {
	transfers := []any{}
	for _, item := range chengxinArray(value) {
		transfer, ok := item.(map[string]any)
		if !ok {
			continue
		}
		transfers = append(transfers, map[string]any{
			"city":         chengxinText(transfer["transferCityName"]),
			"waitDuration": chengxinText(transfer["intervalTimeDesc"]),
		})
	}

	return transfers
}

func chengxinBus(record map[string]any) map[string]any {
	return map[string]any{
		"groupDescription": chengxinText(record[chengxinGroupDescriptionField]),
		"coachNumber":      chengxinText(chengxinPick(record, "coachNo", "busNo")),
		"coachType":        chengxinText(chengxinPick(record, "coachType", "busType")),
		"departureCity":    chengxinText(chengxinPick(record, "depCityName", "departureCity")),
		"arrivalCity":      chengxinText(chengxinPick(record, "arrCityName", "arrivalCity")),
		"departureStation": chengxinText(chengxinPick(record, "depStationName", "departureStation")),
		"arrivalStation":   chengxinText(chengxinPick(record, "arrStationName", "arrivalStation")),
		"departureDate":    chengxinText(chengxinPick(record, "depDate", "departureDate")),
		"departureTime":    chengxinText(chengxinPick(record, "depTime", "departureTime")),
		"arrivalDate":      chengxinText(chengxinPick(record, "arrDate", "arrivalDate")),
		"arrivalTime":      chengxinText(chengxinPick(record, "arrTime", "arrivalTime")),
		"durationMinutes":  chengxinInteger(chengxinPick(record, "runTimeMinutes", "durationMinutes")),
		"duration":         chengxinText(chengxinPick(record, "runTimeDesc", "runTime", "duration")),
		"price":            chengxinText(record["price"]),
		"remainingTickets": chengxinText(chengxinPick(record, "leftTicketNum", "remainingTickets")),
		"tripType":         chengxinText(record["tripType"]),
		"segments":         chengxinTransferSegments(record["segmentList"]),
		"transfers":        chengxinTransferInfo(record["transferInfoList"]),
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinHotel(record map[string]any) map[string]any {
	return map[string]any{
		"groupDescription": chengxinText(record[chengxinGroupDescriptionField]),
		"id":               chengxinText(chengxinPick(record, "resourceId", "hotelId", "id")),
		"name":             chengxinText(chengxinPick(record, "name", "hotelName")),
		"price":            chengxinText(record["price"]),
		"star":             chengxinText(record["star"]),
		"starLevel":        chengxinText(record["starLevel"]),
		"score":            chengxinText(record["score"]),
		"reviewCount":      chengxinText(chengxinPick(record, "commentNum", "reviewCount")),
		"description":      chengxinText(chengxinPick(record, "describe", "description")),
		"address":          chengxinText(record["address"]),
		"city":             chengxinText(chengxinPick(record, "cityName", "city")),
		"district":         chengxinText(chengxinPick(record, "countyName", "district")),
		"businessDistrict": chengxinText(chengxinPick(record, "bdName", "businessDistrict")),
		"imageUrl":         chengxinText(chengxinPick(record, "image", "imageUrl")),
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinScenery(record map[string]any) map[string]any {
	return map[string]any{
		"groupDescription": chengxinText(record[chengxinGroupDescriptionField]),
		"id":               chengxinText(chengxinPick(record, "resourceId", "sceneryId", "id")),
		"name":             chengxinText(record["name"]),
		"city":             chengxinText(chengxinPick(record, "cityName", "city")),
		"star":             chengxinText(record["star"]),
		"score":            chengxinText(record["score"]),
		"reviewCount":      chengxinText(chengxinPick(record, "commentNum", "reviewCount")),
		"price":            chengxinText(record["price"]),
		"description":      chengxinText(chengxinPick(record, "describe", "description")),
		"address":          chengxinText(record["address"]),
		"theme":            chengxinText(record["theme"]),
		"openTime":         chengxinText(chengxinPick(record, "fullOpenTimeString", "openTime")),
		"bestPlayTime":     chengxinText(chengxinPick(record, "bestPlayTime", "playTime")),
		"rankTitle":        chengxinText(record["rankTitle"]),
		"facilities":       chengxinStringArray(chengxinPick(record, "facilityList", "facilities")),
		"imageUrl":         chengxinText(chengxinPick(record, "image", "imageUrl")),
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinTravelProduct(record map[string]any) map[string]any {
	return map[string]any{
		"groupDescription": chengxinText(record[chengxinGroupDescriptionField]),
		"id":               chengxinText(chengxinPick(record, "resourceId", "tripId", "id")),
		"name":             chengxinText(record["name"]),
		"price":            chengxinText(record["price"]),
		"score":            chengxinText(record["score"]),
		"reviewCount":      chengxinText(chengxinPick(record, "commentNum", "reviewCount")),
		"labels":           chengxinStringArray(chengxinPick(record, "labelList", "labels")),
		"destinations":     chengxinStringArray(chengxinPick(record, "destList", "destinations")),
		"imageUrl":         chengxinText(chengxinPick(record, "image", "imageUrl")),
		"bookingUrl":       chengxinBookingURL(record),
	}
}

func chengxinArticle(record map[string]any) map[string]any {
	return map[string]any{
		"name":   chengxinText(chengxinPick(record, "name", "title")),
		"author": chengxinText(chengxinPick(record, "nickName", "author")),
		"url":    chengxinText(chengxinPick(record, "clawRedirectUrl", "redirectUrl", "link", "url")),
	}
}

func chengxinBookingURL(record map[string]any) any {
	return chengxinText(chengxinPick(record, "clawRedirectUrl", "redirectUrl", "pcRedirectUrl", "wakeLyRedirectUrl"))
}

func chengxinTransitRoutes(value any) []any {
	routes := []any{}
	transitRoute, ok := value.(map[string]any)
	if !ok {
		return routes
	}
	for _, item := range chengxinArray(transitRoute["routes"]) {
		route, ok := item.(map[string]any)
		if !ok {
			continue
		}
		routes = append(routes, map[string]any{
			"departure":       chengxinText(route["departName"]),
			"destination":     chengxinText(route["destName"]),
			"arrivalTime":     chengxinText(route["arriveTime"]),
			"durationSeconds": chengxinNumber(route["duration"]),
			"distanceMeters":  chengxinNumber(route["distance"]),
			"price":           chengxinNonNegativeNumber(route["price"]),
			"steps":           chengxinTransitSteps(route["steps"]),
		})
	}

	return routes
}

func chengxinTransitSteps(value any) []any {
	steps := []map[string]any{}
	for _, group := range chengxinArray(value) {
		if list, ok := group.([]any); ok {
			for _, item := range list {
				if record, ok := item.(map[string]any); ok {
					steps = append(steps, record)
				}
			}
			continue
		}
		if record, ok := group.(map[string]any); ok {
			steps = append(steps, record)
		}
	}

	out := []any{}
	for _, step := range steps {
		vehicle, _ := step["vehicleInfo"].(map[string]any)
		detail, _ := vehicle["detail"].(map[string]any)
		out = append(out, map[string]any{
			"type":               chengxinText(step["stepType"]),
			"instructions":       chengxinText(step["instructions"]),
			"distanceMeters":     chengxinNumber(step["distance"]),
			"durationSeconds":    chengxinNumber(step["duration"]),
			"vehicleType":        chengxinInteger(vehicle["type"]),
			"lineName":           chengxinText(detail["name"]),
			"direction":          chengxinText(detail["directText"]),
			"departureStation":   chengxinText(chengxinPick(detail, "onStation", "departureStation")),
			"arrivalStation":     chengxinText(chengxinPick(detail, "offStation", "arriveStation")),
			"stopCount":          chengxinInteger(detail["stopNum"]),
			"firstDepartureTime": chengxinText(detail["firstTime"]),
			"lastDepartureTime":  chengxinText(detail["lastTime"]),
		})
	}

	return out
}

func chengxinArray(value any) []any {
	if list, ok := value.([]any); ok {
		return list
	}

	return nil
}

func chengxinPick(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func chengxinPickWith(record map[string]any, fallback any, keys ...string) any {
	if value := chengxinPick(record, keys...); value != nil {
		return value
	}

	return fallback
}

func chengxinText(value any) any {
	if text, ok := chengxinString(value); ok {
		return text
	}

	return nil
}

func chengxinString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case json.Number:
		return typed.String(), true
	default:
		return "", false
	}
}

func chengxinStringArray(value any) []any {
	out := []any{}
	for _, item := range chengxinArray(value) {
		if text, ok := chengxinString(item); ok {
			out = append(out, text)
		}
	}

	return out
}

func chengxinInteger(value any) any {
	parsed, ok := chengxinNumeric(value)
	if !ok || parsed != math.Trunc(parsed) {
		return nil
	}

	return int(parsed)
}

func chengxinNumber(value any) any {
	parsed, ok := chengxinNumeric(value)
	if !ok {
		return nil
	}

	return parsed
}

func chengxinNonNegativeNumber(value any) any {
	parsed, ok := chengxinNumeric(value)
	if !ok || parsed < 0 {
		return nil
	}

	return parsed
}

func chengxinNumeric(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0, false
		}
		return typed, true
	case int:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return 0, false
		}
		return parsed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}
