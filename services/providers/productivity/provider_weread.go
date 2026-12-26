package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wereadDefaultBaseURL = "https://i.weread.qq.com"
const wereadSkillVersion = "1.0.5"

type wereadExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWereadExecutor() *wereadExecutor {
	return &wereadExecutor{client: http.DefaultClient, baseURL: wereadDefaultBaseURL}
}

var wereadRoutes = map[string]string{
	"weread.search":                  "/store/search",
	"weread.get_book":                "/book/info",
	"weread.list_chapters":           "/book/chapterinfo",
	"weread.get_reading_progress":    "/book/getprogress",
	"weread.get_shelf":               "/shelf/sync",
	"weread.list_notebooks":          "/user/notebooks",
	"weread.list_highlights":         "/book/bookmarklist",
	"weread.list_my_reviews":         "/review/list/mine",
	"weread.get_underline_stats":     "/book/underlines",
	"weread.list_popular_highlights": "/book/bestbookmarks",
	"weread.list_highlight_reviews":  "/book/readreviews",
	"weread.get_review":              "/review/single",
	"weread.get_reading_stats":       "/readdata/detail",
	"weread.list_book_reviews":       "/review/list",
	"weread.list_recommendations":    "/book/recommend",
	"weread.list_similar_books":      "/book/similar",
}

func (e *wereadExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiName, ok := wereadRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "WeRead", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for key, value := range req.Input {
		body[key] = value
	}
	if req.ActionID == "weread.list_similar_books" {
		if _, exists := body["count"]; !exists {
			body["count"] = 12
		}
		if _, exists := body["maxIdx"]; !exists {
			body["maxIdx"] = 0
		}
	}
	body["api_name"] = apiName
	body["skill_version"] = wereadSkillVersion

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/api/agent/gateway",
		Body:   body,
		Headers: map[string]string{
			"Authorization": auth.HeaderValue,
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, _ := providers.ProviderJSONValue(raw)
	errorCode := ""
	if object, ok := record.(map[string]any); ok {
		switch code := object["errcode"].(type) {
		case float64:
			if code != 0 {
				errorCode = strconv.FormatFloat(code, 'f', -1, 64)
			}
		case string:
			if code != "" && code != "0" {
				errorCode = code
			}
		}
	}
	if status < 200 || status >= 300 || errorCode != "" {
		message := wereadErrorMessage(record, status, raw)
		if errorCode != "" {
			message = "WeRead request failed (errcode " + errorCode + "): " + message
		}
		message = providers.ProviderRedactKey(message, secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	result, ok := record.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeRead response was not an object.")
	}
	if upgrade, ok := result["upgrade_info"].(map[string]any); ok {
		message := providers.ProviderRedactKey(providers.ProviderStringValue(upgrade["message"]), secret)
		if message != "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeRead integration version %s requires an update: %s", wereadSkillVersion, message)
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeRead integration version %s requires an update.", wereadSkillVersion)
	}
	return result, nil
}

func wereadErrorMessage(record any, status int, raw []byte) string {
	object, _ := record.(map[string]any)
	if object != nil {
		for _, key := range []string{"errmsg", "message", "error"} {
			if text := providers.ProviderStringValue(object[key]); text != "" {
				return text
			}
		}
	}
	if message := providers.ProviderRESTMessage(raw); message != "" {
		return message
	}
	return "HTTP " + strconv.Itoa(status)
}
