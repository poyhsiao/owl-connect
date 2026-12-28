package productivity

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const timebuzzerBaseURL = "https://my.timebuzzer.com/open-api"

type timebuzzerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTimebuzzerExecutor() *timebuzzerExecutor {
	return &timebuzzerExecutor{client: http.DefaultClient, baseURL: timebuzzerBaseURL}
}

func (e *timebuzzerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "timeBuzzer",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "APIKey "),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "timebuzzer.get_activity", "timebuzzer.update_activity", "timebuzzer.delete_activity":
				_, err := providers.ProviderPositiveInt(input, "activityId")
				return err
			case "timebuzzer.list_activities":
				_, err := providers.ProviderPositiveInt(input, "count")
				return err
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "timebuzzer.create_activity" && action != "timebuzzer.update_activity" {
				return input, nil
			}
			body := map[string]any{}
			for _, key := range []string{"tiles", "startDate", "endDate", "startUtcOffset", "endUtcOffset", "note", "userId", "billed", "customData"} {
				if value, ok := input[key]; ok {
					body[key] = value
				}
			}
			if action == "timebuzzer.update_activity" {
				body["activityId"] = input["activityId"]
			}
			return body, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			if action == "timebuzzer.update_activity" || action == "timebuzzer.delete_activity" {
				return map[string]any{"success": true}, nil
			}
			if action == "timebuzzer.list_layers" || action == "timebuzzer.list_tiles" {
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "timeBuzzer response must be an array.")
				}
				key := "layers"
				if action == "timebuzzer.list_tiles" {
					key = "tiles"
				}
				return map[string]any{key: items}, nil
			}
			return payload, nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action == "timebuzzer.list_tiles" {
				if archived := providers.ProviderOptionalString(input, "archived"); archived != "" {
					return map[string]string{"archived": archived}
				}
			}
			if action == "timebuzzer.list_activities" {
				query := map[string]string{}
				if count, ok, err := providers.ProviderOptionalInt(input, "count"); err == nil && ok {
					query["count"] = strconv.Itoa(count)
				}
				if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok {
					query["offset"] = strconv.Itoa(offset)
				}
				if embedTiles, ok, err := providers.ProviderOptionalBool(input, "embedTiles"); err == nil && ok && embedTiles {
					query["embed"] = "tile"
				}
				return query
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"timebuzzer.get_current_user": {Path: "/account/me"},
			"timebuzzer.list_layers":      {Path: "/layers"},
			"timebuzzer.list_tiles":       {Path: "/tiles"},
			"timebuzzer.list_activities":  {Path: "/activities"},
			"timebuzzer.get_activity":     {Path: "/activities/{activityId}", PathParams: map[string]string{"activityId": "activityId"}},
			"timebuzzer.create_activity":  {Method: http.MethodPost, Path: "/activities", ForwardInput: true},
			"timebuzzer.update_activity":  {Method: http.MethodPut, Path: "/activities/{activityId}", PathParams: map[string]string{"activityId": "activityId"}, ForwardInput: true},
			"timebuzzer.delete_activity":  {Method: http.MethodDelete, Path: "/activities/{activityId}", PathParams: map[string]string{"activityId": "activityId"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
