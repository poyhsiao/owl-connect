package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cartesBaseURL = "https://cartes.io/api"

// cartesExecutor implements the Cartes.io map, marker and user actions.
type cartesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCartesExecutor() *cartesExecutor {
	return &cartesExecutor{client: http.DefaultClient, baseURL: cartesBaseURL}
}

func (e *cartesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cartes.get_current_user", "cartes.list_maps", "cartes.search_maps", "cartes.create_map",
		"cartes.get_map", "cartes.update_map", "cartes.delete_map", "cartes.list_markers",
		"cartes.list_public_markers", "cartes.create_marker", "cartes.get_marker", "cartes.update_marker",
		"cartes.delete_marker", "cartes.create_marker_location", "cartes.list_categories",
		"cartes.list_related_maps", "cartes.list_users", "cartes.get_user":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cartes.io", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	input := req.Input
	switch req.ActionID {
	case "cartes.get_current_user":
		return e.getObject(ctx, "user", "user", nil, auth, secret)
	case "cartes.list_maps":
		query := url.Values{}
		cartesAddArray(query, "ids", input["ids"])
		cartesAddArray(query, "category_ids", input["categoryIds"])
		if value, ok := input["withMine"].(bool); ok && value {
			query.Set("withMine", "true")
		}
		if value := cartesTrimmed(input, "orderBy"); value != "" {
			query.Set("orderBy", value)
		}
		cartesAddNumber(query, "page", input["page"])
		return e.listPage(ctx, "maps", "maps", query, auth, secret)
	case "cartes.search_maps":
		queryText, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		query := url.Values{"q": {queryText}}
		cartesAddNumber(query, "page", input["page"])
		return e.listPage(ctx, "maps/search", "maps", query, auth, secret)
	case "cartes.create_map":
		body := cartesMapBody(input)
		return e.writeObject(ctx, http.MethodPost, "map", "maps", nil, body, auth, secret)
	case "cartes.get_map":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if token := cartesTrimmed(input, "mapToken"); token != "" {
			query.Set("map_token", token)
		}
		return e.getObject(ctx, "map", "maps/"+url.PathEscape(uuid), query, auth, secret)
	case "cartes.update_map":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		body := cartesMapBody(input)
		body["map_token"] = cartesTrimmed(input, "mapToken")
		return e.writeObject(ctx, http.MethodPatch, "map", "maps/"+url.PathEscape(uuid), nil, body, auth, secret)
	case "cartes.delete_map":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if token := cartesTrimmed(input, "mapToken"); token != "" {
			query.Set("map_token", token)
		}
		return e.delete(ctx, "maps/"+url.PathEscape(uuid), query, auth, secret)
	case "cartes.list_markers":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if token := cartesTrimmed(input, "mapToken"); token != "" {
			query.Set("map_token", token)
		}
		if value, ok := input["showExpired"].(bool); ok && value {
			query.Set("show_expired", "true")
		}
		return e.listObjects(ctx, "markers", "maps/"+url.PathEscape(uuid)+"/markers", query, auth, secret)
	case "cartes.list_public_markers":
		query := url.Values{}
		cartesAddNumber(query, "category_id", input["categoryId"])
		if value, ok := input["showExpired"].(bool); ok && value {
			query.Set("show_expired", "true")
		}
		cartesAddNumber(query, "page", input["page"])
		return e.listPage(ctx, "markers", "markers", query, auth, secret)
	case "cartes.create_marker":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		if _, _, err := providers.ProviderOptionalNumber(input, "lat"); err != nil {
			return nil, err
		} else if input["lat"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "lat is required.")
		}
		if _, _, err := providers.ProviderOptionalNumber(input, "lng"); err != nil {
			return nil, err
		} else if input["lng"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "lng is required.")
		}
		_, hasCategoryID := input["categoryId"]
		categoryName := cartesTrimmed(input, "categoryName")
		if !hasCategoryID && categoryName == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either categoryId or categoryName is required.")
		}
		if hasCategoryID && categoryName != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide either categoryId or categoryName, not both.")
		}
		return e.writeObject(ctx, http.MethodPost, "marker", "maps/"+url.PathEscape(uuid)+"/markers", nil, cartesMarkerBody(input), auth, secret)
	case "cartes.get_marker":
		path, query, err := cartesMarkerPath(input)
		if err != nil {
			return nil, err
		}
		return e.getObject(ctx, "marker", path, query, auth, secret)
	case "cartes.update_marker":
		path, _, err := cartesMarkerPath(input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"map_token":   cartesTrimmed(input, "mapToken"),
			"description": input["description"],
			"is_spam":     input["isSpam"],
		}
		return e.writeObject(ctx, http.MethodPatch, "marker", path, nil, body, auth, secret)
	case "cartes.delete_marker":
		path, query, err := cartesMarkerPath(input)
		if err != nil {
			return nil, err
		}
		return e.delete(ctx, path, query, auth, secret)
	case "cartes.create_marker_location":
		path, _, err := cartesMarkerPath(input)
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"lat", "lng"} {
			if input[name] == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
			}
		}
		body := map[string]any{
			"map_token": cartesTrimmed(input, "mapToken"),
			"lat":       input["lat"],
			"lng":       input["lng"],
			"zoom":      input["zoom"],
			"elevation": input["elevation"],
			"heading":   input["heading"],
			"pitch":     input["pitch"],
			"roll":      input["roll"],
			"speed":     input["speed"],
		}
		return e.writeObject(ctx, http.MethodPost, "marker", path+"/locations", nil, body, auth, secret)
	case "cartes.list_categories":
		return e.listObjects(ctx, "categories", "categories", nil, auth, secret)
	case "cartes.list_related_maps":
		uuid, err := providers.ProviderInputString(input, "mapUuid")
		if err != nil {
			return nil, err
		}
		return e.listObjects(ctx, "maps", "maps/"+url.PathEscape(uuid)+"/related", nil, auth, secret)
	case "cartes.list_users":
		query := url.Values{}
		cartesAddArray(query, "with", input["with"])
		cartesAddNumber(query, "page", input["page"])
		return e.listPage(ctx, "users", "users", query, auth, secret)
	default:
		username, err := providers.ProviderInputString(input, "username")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		cartesAddArray(query, "with", input["with"])
		return e.getObject(ctx, "user", "users/"+url.PathEscape(username), query, auth, secret)
	}
}

func (e *cartesExecutor) getObject(ctx context.Context, field, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, http.MethodGet, path, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cartes.io %s response did not include an object", field)
	}

	return map[string]any{field: record}, nil
}

func (e *cartesExecutor) listObjects(ctx context.Context, field, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, http.MethodGet, path, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	items, err := cartesObjectArray(payload, "Cartes.io "+field)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: items}, nil
}

func (e *cartesExecutor) listPage(ctx context.Context, field, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, http.MethodGet, path, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	page, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cartes.io paginated response did not include an object")
	}
	data, err := cartesObjectArray(page["data"], "Cartes.io "+field)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: data, "page": page}, nil
}

func (e *cartesExecutor) writeObject(ctx context.Context, method, field, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, method, path, query, body, auth, secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cartes.io %s response did not include an object", field)
	}

	return map[string]any{field: record}, nil
}

func (e *cartesExecutor) delete(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	payload, err := e.request(ctx, http.MethodDelete, path, query, nil, auth, secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{"success": true}, nil
	}

	return map[string]any{"success": record["success"] == true, "raw": record}, nil
}

func (e *cartesExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	target := e.baseURL + "/" + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"content-type":  "application/json",
		},
	}
	if body != nil {
		call.Body = cartesCompact(body)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := cartesPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(cartesMapError(status, cartesErrorMessage(payload)), secret)
	}

	return payload, nil
}

func cartesPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		return payload
	}

	return text
}

func cartesMapError(status int, message string) error {
	if status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusNotFound {
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusNotFound, Message: message}
	}

	return providers.ProviderStatusError(status, message)
}

func cartesErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "Cartes.io request failed"
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	if errors, ok := record["errors"].(map[string]any); ok {
		for _, value := range errors {
			if items, ok := value.([]any); ok && len(items) > 0 {
				if text, ok := items[0].(string); ok {
					return text
				}
			}
		}
	}

	return "Cartes.io request failed"
}

func cartesObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response did not include an array", label)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s response did not include an object", label)
		}
		out = append(out, record)
	}

	return out, nil
}

func cartesMapBody(input map[string]any) map[string]any {
	return map[string]any{
		"title":                    cartesTrimmed(input, "title"),
		"slug":                     cartesTrimmed(input, "slug"),
		"description":              input["description"],
		"privacy":                  input["privacy"],
		"users_can_create_markers": input["usersCanCreateMarkers"],
	}
}

func cartesMarkerBody(input map[string]any) map[string]any {
	return map[string]any{
		"map_token":     cartesTrimmed(input, "mapToken"),
		"description":   input["description"],
		"category":      input["categoryId"],
		"category_name": cartesTrimmed(input, "categoryName"),
		"lat":           input["lat"],
		"lng":           input["lng"],
		"link":          input["link"],
		"zoom":          input["zoom"],
		"elevation":     input["elevation"],
		"expires_at":    input["expiresAt"],
		"meta":          input["meta"],
		"heading":       input["heading"],
		"pitch":         input["pitch"],
		"roll":          input["roll"],
		"speed":         input["speed"],
		"is_spam":       input["isSpam"],
	}
}

func cartesMarkerPath(input map[string]any) (string, url.Values, error) {
	uuid, err := providers.ProviderInputString(input, "mapUuid")
	if err != nil {
		return "", nil, err
	}
	id, ok, err := providers.ProviderOptionalInt(input, "markerId")
	if err != nil {
		return "", nil, err
	}
	if !ok || id <= 0 {
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "markerId is required.")
	}
	query := url.Values{}
	if token := cartesTrimmed(input, "mapToken"); token != "" {
		query.Set("map_token", token)
	}

	return "maps/" + url.PathEscape(uuid) + "/markers/" + strconv.Itoa(id), query, nil
}

func cartesCompact(body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for key, value := range body {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		out[key] = value
	}

	return out
}

func cartesTrimmed(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return strings.TrimSpace(value)
}

func cartesAddNumber(query url.Values, name string, value any) {
	number, ok := value.(float64)
	if !ok {
		return
	}
	query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
}

func cartesAddArray(query url.Values, name string, value any) {
	var items []any
	switch typed := value.(type) {
	case []any:
		items = typed
	case []string:
		for _, item := range typed {
			items = append(items, item)
		}
	default:
		return
	}
	for _, item := range items {
		switch typed := item.(type) {
		case string:
			query.Add(name+"[]", typed)
		case float64:
			query.Add(name+"[]", strconv.FormatFloat(typed, 'f', -1, 64))
		}
	}
}
