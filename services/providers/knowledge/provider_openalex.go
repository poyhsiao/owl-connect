package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const openalexAPIBaseURL = "https://api.openalex.org"

var openalexEntities = map[string]bool{
	"works": true, "authors": true, "sources": true, "institutions": true,
	"topics": true, "publishers": true, "funders": true,
}

type openalexExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOpenalexExecutor() *openalexExecutor {
	return &openalexExecutor{client: http.DefaultClient, baseURL: openalexAPIBaseURL}
}

func (e *openalexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenAlex", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	switch req.ActionID {
	case "openalex.list_entities":
		entity, err := openalexEntity(req.Input["entity"])
		if err != nil {
			return nil, err
		}
		path = "/" + entity
		openalexListQuery(query, req.Input)
	case "openalex.list_works":
		path = "/works"
		openalexListQuery(query, req.Input)
	case "openalex.get_entity":
		entity, err := openalexEntity(req.Input["entity"])
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/" + entity + "/" + providers.JSEncode(openalexShortID(id))
	case "openalex.get_work":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/works/" + providers.JSEncode(openalexShortID(id))
	case "openalex.autocomplete":
		search, err := providers.ProviderInputString(req.Input, "search")
		if err != nil {
			return nil, err
		}
		path = "/autocomplete"
		query.Set("search", search)
		if req.Input["entity"] != nil {
			entity, err := openalexEntity(req.Input["entity"])
			if err != nil {
				return nil, err
			}
			query.Set("filter", "entity_type:"+entity)
		}
		openalexSetIntQuery(query, "per-page", req.Input["perPage"])
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "OpenAlex")
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("OpenAlex", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "openalex.list_entities", "openalex.list_works":
		list := openalexNormalizeList(payload)
		if req.ActionID == "openalex.list_works" {
			return map[string]any{
				"meta": list["meta"], "works": list["results"],
				"groups": list["groups"], "rawResults": list["rawResults"],
			}, nil
		}
		return list, nil
	case "openalex.get_entity":
		return map[string]any{"entity": openalexNormalizeEntity(payload), "raw": payload}, nil
	case "openalex.get_work":
		return map[string]any{"work": openalexNormalizeWork(payload), "raw": payload}, nil
	case "openalex.autocomplete":
		results := make([]any, 0)
		if rawResults, ok := payload["results"].([]any); ok {
			for _, item := range rawResults {
				record, _ := item.(map[string]any)
				if record == nil {
					continue
				}
				results = append(results, map[string]any{
					"id": openalexNullableString(record["id"]), "openalexId": openalexShortID(openalexString(record["id"])),
					"displayName": openalexNullableString(record["display_name"]), "hint": openalexNullableString(record["hint"]),
					"entityType": openalexNullableString(record["entity_type"]), "citedByCount": openalexNullableInt(record["cited_by_count"]),
					"worksCount": openalexNullableInt(record["works_count"]), "externalId": openalexNullableString(record["external_id"]),
					"raw": record,
				})
			}
		}
		return map[string]any{"meta": openalexNormalizeMeta(payload["meta"]), "results": results, "rawResults": payload["results"]}, nil
	}

	return payload, nil
}

func openalexEntity(value any) (string, error) {
	text, ok := value.(string)
	if !ok || !openalexEntities[strings.TrimSpace(text)] {
		return "", contract.Errorf(contract.ErrInvalidInput, "unsupported OpenAlex entity.")
	}

	return strings.TrimSpace(text), nil
}

func openalexListQuery(query url.Values, input map[string]any) {
	for _, key := range []string{"search", "filter", "sort", "cursor"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	for inputKey, queryKey := range map[string]string{"page": "page", "perPage": "per-page", "sample": "sample", "seed": "seed"} {
		openalexSetIntQuery(query, queryKey, input[inputKey])
	}
	if selectItems, ok, err := providers.ProviderOptionalStrings(input, "select"); err == nil && ok && len(selectItems) > 0 {
		query.Set("select", strings.Join(selectItems, ","))
	}
	if value := providers.ProviderOptionalString(input, "groupBy"); value != "" {
		query.Set("group_by", value)
	}
}

func openalexSetIntQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case int:
		query.Set(key, strconv.Itoa(typed))
	case float64:
		if typed == float64(int(typed)) {
			query.Set(key, strconv.Itoa(int(typed)))
		}
	}
}

func openalexShortID(value string) string {
	value = strings.TrimRight(strings.SplitN(strings.SplitN(value, "?", 2)[0], "#", 2)[0], "/")
	if index := strings.LastIndexByte(value, '/'); index >= 0 {
		return value[index+1:]
	}

	return value
}

func openalexNormalizeList(payload map[string]any) map[string]any {
	rawResults := openalexRecords(payload["results"])
	rawGroups := openalexRecords(payload["group_by"])
	results := make([]any, 0, len(rawResults))
	groups := make([]any, 0, len(rawGroups))
	for _, record := range rawResults {
		results = append(results, openalexNormalizeEntity(record))
	}
	for _, record := range rawGroups {
		groups = append(groups, map[string]any{
			"key":            openalexNullableString(record["key"]),
			"keyDisplayName": openalexNullableString(record["key_display_name"]),
			"count":          openalexNullableInt(record["count"]), "raw": record,
		})
	}

	return map[string]any{
		"meta": openalexNormalizeMeta(payload["meta"]), "results": results,
		"groups": groups, "rawResults": rawResults,
	}
}

func openalexRecords(value any) []map[string]any {
	items, _ := value.([]any)
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func openalexNormalizeMeta(value any) map[string]any {
	meta, _ := value.(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	return map[string]any{
		"count": openalexNullableInt(meta["count"]), "dbResponseTimeMs": openalexNullableInt(meta["db_response_time_ms"]),
		"page": openalexNullableInt(meta["page"]), "perPage": openalexNullableInt(meta["per_page"]),
		"nextCursor": openalexNullableString(meta["next_cursor"]), "groupsCount": openalexNullableInt(meta["groups_count"]),
		"raw": meta,
	}
}

func openalexNormalizeEntity(raw map[string]any) map[string]any {
	displayName := openalexNullableString(raw["display_name"])
	if displayName == nil {
		displayName = openalexNullableString(raw["title"])
	}
	return map[string]any{
		"id": openalexNullableString(raw["id"]), "openalexId": openalexShortID(openalexString(raw["id"])),
		"displayName": displayName, "worksCount": openalexNullableInt(raw["works_count"]),
		"citedByCount": openalexNullableInt(raw["cited_by_count"]),
		"homepageUrl":  openalexNullableString(raw["homepage_url"]), "raw": raw,
	}
}

func openalexNormalizeWork(raw map[string]any) map[string]any {
	title := openalexNullableString(raw["title"])
	if title == nil {
		title = openalexNullableString(raw["display_name"])
	}
	return map[string]any{
		"id": openalexNullableString(raw["id"]), "openalexId": openalexShortID(openalexString(raw["id"])),
		"doi": openalexNullableString(raw["doi"]), "title": title,
		"publicationYear": openalexNullableInt(raw["publication_year"]),
		"publicationDate": openalexNullableString(raw["publication_date"]), "type": openalexNullableString(raw["type"]),
		"citedByCount":       openalexNullableInt(raw["cited_by_count"]),
		"openAccessUrl":      openalexNestedString(raw["open_access"], "oa_url"),
		"primaryLocationUrl": openalexNestedString(raw["primary_location"], "landing_page_url"),
		"raw":                raw,
	}
}

func openalexString(value any) string {
	text, _ := value.(string)
	return text
}

func openalexNullableString(value any) any {
	text, ok := value.(string)
	if !ok || text == "" {
		return nil
	}

	return text
}

func openalexNullableInt(value any) any {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	}

	return nil
}

func openalexNestedString(value any, key string) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return openalexNullableString(record[key])
}
