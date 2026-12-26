package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ritekitAPIBaseURL = "https://api.ritekit.com"

type ritekitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRitekitExecutor() *ritekitExecutor {
	return &ritekitExecutor{client: http.DefaultClient, baseURL: ritekitAPIBaseURL}
}

type ritekitRoute struct {
	path     string
	query    []string
	required []string
	normal   string
}

var ritekitRoutes = map[string]ritekitRoute{
	"ritekit.get_hashtag_stats": {
		path: "/v1/stats/multiple-hashtags", query: []string{"tags"}, required: []string{"tags"}, normal: "stats",
	},
	"ritekit.auto_hashtag": {
		path: "/v1/stats/auto-hashtag", query: []string{"post", "maxHashtags", "hashtagPosition"}, required: []string{"post"}, normal: "post",
	},
	"ritekit.suggest_hashtags_for_text": {
		path: "/v1/stats/hashtag-suggestions", query: []string{"text"}, required: []string{"text"}, normal: "suggestions",
	},
	"ritekit.suggest_hashtags_for_url": {
		path: "/v2/stats/hashtags-for-url", query: []string{"pageUrl"}, required: []string{"pageUrl"}, normal: "suggestions",
	},
	"ritekit.suggest_hashtags_for_image": {
		path: "/v1/stats/hashtag-suggestions-image", query: []string{"imageUrl"}, required: []string{"imageUrl"}, normal: "suggestions",
	},
	"ritekit.list_trending_hashtags": {
		path: "/v1/search/trending", query: []string{"green", "latin"}, normal: "trending",
	},
	"ritekit.clean_banned_instagram_hashtags": {
		path: "/v2/instagram/hashtags-cleaner", query: []string{"post"}, required: []string{"post"}, normal: "banned",
	},
}

func (e *ritekitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ritekitRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "RiteKit", providers.APIKeyQuery("client_id"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	for _, name := range route.required {
		if name == "tags" {
			tags, err := providers.ProviderInputStrings(input, "tags")
			if err != nil || len(tags) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be a non-empty array of strings.")
			}
			query.Set("tags", strings.Join(tags, ","))
			continue
		}
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return nil, err
		}
		query.Set(name, value)
	}
	for _, name := range route.query {
		if query.Has(name) {
			continue
		}
		switch name {
		case "green", "latin":
			value, ok, err := providers.ProviderOptionalBool(input, name)
			if err != nil {
				return nil, err
			}
			if ok {
				if value {
					query.Set(name, "1")
				} else {
					query.Set(name, "0")
				}
			}
		case "maxHashtags", "hashtagPosition":
			value, ok, err := providers.ProviderOptionalInt(input, name)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(name, strconv.Itoa(value))
			}
		}
	}
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    providers.ProviderURL(e.baseURL, route.path, query),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil && (status < 200 || status >= 300) {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "RiteKit")
	}
	record, ok := payload.(map[string]any)
	if status < 200 || status >= 300 || record["result"] == false {
		message := providers.ProviderErrorMessage(payload)
		if code, ok := providers.ProviderInteger(record["code"]); ok && code >= 400 {
			status = code
		}
		if message == "" {
			message = "RiteKit request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RiteKit returned an invalid payload.")
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return ritekitNormalize(route.normal, record), nil
}

func ritekitNormalize(kind string, record map[string]any) map[string]any {
	code, _ := providers.ProviderInteger(record["code"])
	message := ritekitText(record["message"])
	switch kind {
	case "stats":
		return map[string]any{
			"code": code, "message": message,
			"hashtags":    ritekitStrings(record["hashtags"]),
			"stats":       ritekitMetrics(record["stats"], false),
			"colorLabels": ritekitStrings(record["color"]),
		}
	case "post":
		return map[string]any{"code": code, "message": message, "post": ritekitString(record["post"])}
	case "suggestions":
		items := record["data"]
		if items == nil {
			items = record["hashtags"]
		}
		return map[string]any{"code": code, "message": message, "hashtags": ritekitMetrics(items, false)}
	case "trending":
		return map[string]any{"code": code, "message": message, "hashtags": ritekitMetrics(record["tags"], true)}
	default:
		return map[string]any{
			"message":        message,
			"post":           ritekitString(record["post"]),
			"bannedHashtags": ritekitStrings(record["bannedHashtags"]),
		}
	}
}

func ritekitMetrics(value any, trending bool) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tag := ritekitString(record["tag"])
		if tag == "" {
			tag = ritekitString(record["hashtag"])
		}
		entry := map[string]any{
			"tag": tag, "raw": record,
			"tweets":   ritekitNullableNumber(record["tweets"]),
			"exposure": ritekitNullableNumber(record["exposure"]),
			"retweets": ritekitNullableNumber(record["retweets"]),
			"links":    ritekitNullableNumber(record["links"]),
			"mentions": ritekitNullableNumber(record["mentions"]),
			"color":    ritekitNullableInt(record["color"]),
		}
		if trending {
			entry["photos"] = ritekitNullableNumber(record["photos"])
		} else {
			hashtag := ritekitString(record["hashtag"])
			if hashtag == "" {
				hashtag = tag
			}
			entry["hashtag"] = hashtag
			entry["images"] = ritekitNullableNumber(record["images"])
			entry["mediaCount"] = ritekitNullableNumber(record["mediaCount"])
		}
		out = append(out, entry)
	}
	return out
}

func ritekitStrings(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, strings.TrimSpace(text))
		}
	}
	return out
}

func ritekitText(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	return text
}

func ritekitString(value any) string {
	text, _ := value.(string)
	return text
}

func ritekitNullableNumber(value any) any {
	number, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": value}, "v")
	if err != nil || !ok {
		return nil
	}
	return number
}

func ritekitNullableInt(value any) any {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{"v": value}, "v")
	if err != nil || !ok {
		return nil
	}
	return number
}
