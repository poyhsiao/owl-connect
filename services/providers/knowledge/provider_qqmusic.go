package knowledge

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	qqmusicAPIBaseURL   = "https://a.y.qq.com"
	qqmusicSkillVersion = "0.0.3"
)

type qqmusicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQqmusicExecutor() *qqmusicExecutor {
	return &qqmusicExecutor{client: http.DefaultClient, baseURL: qqmusicAPIBaseURL}
}

var qqmusicRoutes = map[string]string{
	"qqmusic.search":               "/discover/search",
	"qqmusic.get_daily_mix":        "/discover/daily-mix",
	"qqmusic.get_radio":            "/discover/radio",
	"qqmusic.list_ai_playlists":    "/discover/ai-playlists",
	"qqmusic.list_charts":          "/charts",
	"qqmusic.get_chart":            "/charts/detail",
	"qqmusic.get_playlist":         "/playlists/detail",
	"qqmusic.get_listening_report": "/me/report",
}

func (e *qqmusicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qqmusicRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "QQ Music", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	params := map[string]any{}
	for key, value := range req.Input {
		if value != nil {
			params[key] = value
		}
	}
	switch req.ActionID {
	case "qqmusic.search":
		if _, ok := params["type"]; !ok {
			params["type"] = "0"
		}
	case "qqmusic.get_listening_report":
		if _, ok := params["timeKey"]; !ok {
			params["timeKey"] = "m"
		}
	case "qqmusic.list_ai_playlists":
		params["reqType"] = "all"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + route,
		Body:   map[string]any{"params": params, "comm": map[string]any{"skill_version": qqmusicSkillVersion}},
		Headers: map[string]string{
			"Authorization": auth.HeaderValue,
			"content-type":  "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	success := status >= 200 && status < 300 && record != nil && qqmusicCodesOK([]any{record["ret"], record["sub_ret"]})
	if !success {
		codes := ""
		if record != nil {
			parts := make([]string, 0, 2)
			for _, code := range []any{record["ret"], record["sub_ret"]} {
				if code != nil {
					parts = append(parts, providers.ProviderStringValue(code))
				}
			}
			codes = strings.Join(parts, "/")
		}
		message := ""
		if record != nil {
			message = providers.ProviderOptionalString(record, "msg")
			if message == "" {
				message = providers.ProviderErrorMessage(record)
			}
		}
		if message == "" {
			message = "QQ Music request failed with HTTP " + strconv.Itoa(status) + "."
		}
		if codes != "" {
			message = "(" + codes + "): " + message
		}
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	return record, nil
}

func qqmusicCodesOK(codes []any) bool {
	for _, code := range codes {
		if code == nil {
			continue
		}
		switch value := code.(type) {
		case float64:
			if value != 0 {
				return false
			}
		case int:
			if value != 0 {
				return false
			}
		case string:
			if value != "0" {
				return false
			}
		default:
			return false
		}
	}
	return true
}
