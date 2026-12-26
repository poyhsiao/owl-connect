package knowledge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const ticketmasterBaseURL = "https://app.ticketmaster.com"

type ticketmasterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTicketmasterExecutor() *ticketmasterExecutor {
	return &ticketmasterExecutor{client: http.DefaultClient, baseURL: ticketmasterBaseURL}
}

func (e *ticketmasterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ticketmaster", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "ticketmaster.get_section_map_image" {
		return e.sectionMapImage(ctx, req.Input, auth, secret)
	}
	if req.ActionID == "ticketmaster.execute_season_ticketing_command" {
		return e.seasonTicketingCommand(ctx, req.Input, auth, secret)
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "ticketmaster.get_event_images" {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, key := range []string{"locale", "domain"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		payload, err := e.callJSON(ctx, e.baseURL+"/discovery/v2/events/"+providers.JSEncode(id)+"/images.json", query, auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"eventId": id, "images": payload["images"], "raw": payload}, nil
	}

	route, ok := ticketmasterRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if route.idKey {
		if _, err := providers.ProviderInputString(input, "id"); err != nil {
			return nil, err
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	if route.idKey {
		id, _ := providers.ProviderInputString(input, "id")
		path := strings.ReplaceAll(route.path, "{id}", providers.JSEncode(id))
		payload, err := e.callJSON(ctx, e.baseURL+"/discovery/v2"+path, query, auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{route.resultKey: ticketmasterNormalizeEntity(payload)}, nil
	}

	payload, err := e.callJSON(ctx, e.baseURL+"/discovery/v2"+route.path, query, auth, secret)
	if err != nil {
		return nil, err
	}
	out := map[string]any{route.resultKey: ticketmasterEmbedded(payload, route.collection)}
	if route.multi {
		for _, key := range []string{"events", "attractions", "venues"} {
			if key != route.collection {
				out[key] = ticketmasterEmbedded(payload, key)
			}
		}
		out["spellcheck"] = payload["spellcheck"]
		out["raw"] = payload
	}
	out["page"] = ticketmasterPage(payload["page"])
	out["links"] = payload["_links"]

	return out, nil
}

func (e *ticketmasterExecutor) callJSON(ctx context.Context, target string, query url.Values, auth providers.APIKeyAuth, secret string) (map[string]any, error) {
	payload, err := providers.APIKeyCall(ctx, e.client, "Ticketmaster", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: providers.ProviderURL(target, "", query),
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ticketmaster response must be an object.")
	}

	return record, nil
}

type ticketmasterRoute struct {
	path       string
	query      []string
	resultKey  string
	collection string
	idKey      bool
	multi      bool
}

var ticketmasterRoutes = map[string]ticketmasterRoute{
	"ticketmaster.get_events": {
		path: "/events.json", resultKey: "events", collection: "events",
		query: []string{"id", "keyword", "attractionId", "venueId", "postalCode", "latlong", "geoPoint", "radius", "unit", "locale", "source", "page", "size", "sort", "city", "stateCode", "countryCode", "dmaId", "marketId", "startDateTime", "endDateTime", "onsaleStartDateTime", "onsaleEndDateTime", "segmentId", "segmentName", "classificationId", "classificationName", "genreId", "subGenreId", "promoterId", "includeSpellcheck", "includeFamily", "typeId", "subTypeId"},
	},
	"ticketmaster.get_attractions": {
		path: "/attractions.json", resultKey: "attractions", collection: "attractions",
		query: []string{"keyword", "source", "page", "size", "sort", "countryCode", "classificationName", "segmentId", "genreId", "subGenreId", "subSegmentId", "type", "attractionId", "includeTest"},
	},
	"ticketmaster.get_venues": {
		path: "/venues.json", resultKey: "venues", collection: "venues",
		query: []string{"id", "keyword", "city", "stateCode", "countryCode", "postalCode", "latlong", "radius", "page", "size", "sort", "dmaId"},
	},
	"ticketmaster.get_suggestions": {
		path: "/suggest", resultKey: "events", collection: "events", multi: true,
		query: []string{"keyword", "source", "locale", "countryCode", "latlong", "geoPoint", "radius", "unit", "size", "segmentId", "includeTBA", "includeTBD", "includeFuzzy", "includeSpellcheck", "clientVisibility", "domain"},
	},
	"ticketmaster.get_classifications": {
		path: "/classifications.json", resultKey: "classifications", collection: "classifications",
		query: []string{"countryCode", "locale", "domain", "page", "size", "classificationId"},
	},
	"ticketmaster.get_event_details":          {path: "/events/{id}.json", resultKey: "event", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_attraction_details":     {path: "/attractions/{id}.json", resultKey: "attraction", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_venue_details":          {path: "/venues/{id}.json", resultKey: "venue", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_classification_details": {path: "/classifications/{id}.json", resultKey: "classification", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_segment_details":        {path: "/segments/{id}.json", resultKey: "segment", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_genre_details":          {path: "/genres/{id}.json", resultKey: "genre", idKey: true, query: []string{"locale", "domain"}},
	"ticketmaster.get_subgenre_details":       {path: "/subgenres/{id}.json", resultKey: "subGenre", idKey: true, query: []string{"locale", "domain"}},
}

func ticketmasterEmbedded(payload map[string]any, key string) []any {
	embedded, _ := payload["_embedded"].(map[string]any)
	if embedded == nil {
		return []any{}
	}
	items, ok := embedded[key].([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			result = append(result, ticketmasterNormalizeEntity(record))
		}
	}

	return result
}

func ticketmasterNormalizeEntity(record map[string]any) map[string]any {
	out := map[string]any{"raw": record}
	for _, key := range []string{"id", "name", "type", "url", "locale", "info", "pleaseNote", "dates", "sales", "priceRanges", "images", "classifications", "postalCode", "address", "location", "primary", "segment", "genre", "subGenre", "upcomingEvents", "externalLinks"} {
		if value, ok := record[key]; ok {
			out[key] = value
		}
	}
	if city, ok := record["city"].(map[string]any); ok {
		out["cityName"] = city["name"]
	}
	if state, ok := record["state"].(map[string]any); ok {
		out["stateCode"] = state["stateCode"]
	}
	if country, ok := record["country"].(map[string]any); ok {
		out["countryCode"] = country["countryCode"]
	}
	if embedded, ok := record["_embedded"].(map[string]any); ok {
		for _, key := range []string{"venues", "attractions"} {
			items, _ := embedded[key].([]any)
			refs := make([]any, 0, len(items))
			for _, item := range items {
				if ref, ok := item.(map[string]any); ok {
					refs = append(refs, map[string]any{"id": ref["id"], "name": ref["name"], "type": ref["type"]})
				}
			}
			out[key] = refs
		}
	}

	return out
}

func ticketmasterPage(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	page := map[string]any{}
	for _, key := range []string{"size", "totalElements", "totalPages", "number"} {
		num, _, _ := providers.ProviderOptionalNumber(record, key)
		page[key] = num
	}

	return page
}

func (e *ticketmasterExecutor) sectionMapImage(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	eventID, err := providers.ProviderInputString(input, "eventId")
	if err != nil {
		return nil, err
	}
	systemID, err := providers.ProviderInputString(input, "systemId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for key, from := range map[string]string{"placeId": "placeId", "domain": "domain", "width": "width", "pinWidth": "pinWidth", "showLabels": "showLabels"} {
		if value, ok := input[from]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	if names, ok, err := providers.ProviderOptionalStrings(input, "sectionNames"); err != nil {
		return nil, err
	} else if ok {
		query.Set("sectionNames", strings.Join(names, ","))
	}
	if auth.QueryName != "" {
		query.Set(auth.QueryName, auth.QueryValue)
	}
	target := e.baseURL + "/partners/v1/events/" + providers.JSEncode(eventID) + "/images/" + providers.JSEncode(systemID) + "/map"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: providers.ProviderURL(target, "", query),
		Headers: map[string]string{"accept": "image/*, application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusNoContent {
		return map[string]any{"imageAvailable": false, "contentType": nil, "imageBase64": nil}, nil
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRESTMessage(raw)
		if message == "" {
			message = "Ticketmaster section-map image request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	if encoded == "" {
		return map[string]any{"imageAvailable": false, "contentType": nil, "imageBase64": nil}, nil
	}

	return map[string]any{"imageAvailable": true, "contentType": "image/jpeg", "imageBase64": encoded}, nil
}

func (e *ticketmasterExecutor) seasonTicketingCommand(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	product := "sth-customer"
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "product")); value != "" {
		product = value
	}
	maxAttempts := 5
	if value, ok, err := providers.ProviderOptionalInt(input, "maxPollAttempts"); err != nil {
		return nil, err
	} else if ok {
		maxAttempts = value
	}
	if maxAttempts < 1 || maxAttempts > 20 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "maxPollAttempts must be between 1 and 20.")
	}
	pollDelayMs := 500
	if value, ok, err := providers.ProviderOptionalInt(input, "pollDelayMs"); err != nil {
		return nil, err
	} else if ok {
		pollDelayMs = value
	}
	if pollDelayMs < 0 || pollDelayMs > 10000 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "pollDelayMs must be between 0 and 10000.")
	}
	header, _, err := providers.ProviderOptionalObject(input, "header")
	if err != nil {
		return nil, err
	}
	command, _, err := providers.ProviderOptionalObject(input, "command")
	if err != nil {
		return nil, err
	}
	cookies, _, err := providers.ProviderOptionalObject(input, "cookies")
	if err != nil {
		return nil, err
	}
	cookieJar := map[string]string{}
	for key, value := range cookies {
		if text, ok := value.(string); ok {
			cookieJar[key] = text
		}
	}
	requestHeader := map[string]any{}
	for from, to := range map[string]string{"ver": "ver", "srcSysName": "src_sys_name", "srcSysType": "src_sys_type", "archticsVersion": "archtics_version"} {
		if value, ok := header[from]; ok {
			requestHeader[to] = value
		}
	}
	requestCommand := map[string]any{}
	for from, to := range map[string]string{"cmd": "cmd", "dsn": "dsn", "uid": "uid", "additionalParams": "additional_params"} {
		if value, ok := command[from]; ok {
			requestCommand[to] = value
		}
	}
	dsn, _ := requestCommand["dsn"].(string)
	body, err := json.Marshal(map[string]any{"header": requestHeader, "command1": requestCommand})
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Ticketmaster season ticketing body is invalid.")
	}

	var responseHeader http.Header
	for attempt := range maxAttempts {
		headers := map[string]string{"apikey": secret, "content-type": "application/json"}
		if len(cookieJar) > 0 {
			parts := make([]string, 0, len(cookieJar))
			for key, value := range cookieJar {
				parts = append(parts, key+"="+value)
			}
			headers["cookie"] = strings.Join(parts, "; ")
		}
		target := e.baseURL + "/" + providers.JSEncode(product) + "/ticketing_services.aspx?dsn=" + providers.JSEncode(dsn)
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost, URL: target, RawBody: string(body),
			Headers: headers, ResponseHeader: &responseHeader,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		for _, cookie := range responseHeader.Values("Set-Cookie") {
			if idx := strings.Index(cookie, ";"); idx >= 0 {
				cookie = cookie[:idx]
			}
			if idx := strings.Index(cookie, "="); idx > 0 {
				cookieJar[strings.TrimSpace(cookie[:idx])] = strings.TrimSpace(cookie[idx+1:])
			}
		}
		if status == http.StatusAccepted {
			if attempt == maxAttempts-1 {
				return ticketmasterSeasonResult(raw, status, cookieJar, true)
			}
			if pollDelayMs > 0 {
				select {
				case <-ctx.Done():
					return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Ticketmaster request failed: %s.", ctx.Err()), secret)
				case <-time.After(time.Duration(pollDelayMs) * time.Millisecond):
				}
			}
			continue
		}
		if status < 200 || status >= 300 {
			message := providers.ProviderRESTMessage(raw)
			if message == "" {
				message = "ticketmaster season ticketing request failed with " + strconv.Itoa(status)
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		return ticketmasterSeasonResult(raw, status, cookieJar, false)
	}

	return ticketmasterSeasonResult([]byte(`{}`), http.StatusAccepted, cookieJar, true)
}

func ticketmasterSeasonResult(raw []byte, status int, cookies map[string]string, queued bool) (any, error) {
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	out := map[string]any{"statusCode": status, "queued": queued, "cookies": cookies, "raw": record}
	for _, key := range []string{"status", "message", "error_code", "data"} {
		if value, ok := record[key]; ok {
			if key == "error_code" {
				out["errorCode"] = value
			} else {
				out[key] = value
			}
		}
	}
	return out, nil
}
