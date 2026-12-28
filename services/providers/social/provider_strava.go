package social

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const stravaAPIBaseURL = "https://www.strava.com/api/v3"

type StravaRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var stravaRequiredFields = map[string][]string{
	"strava.create_activity":            []string{"name", "sportType", "startDateLocal", "elapsedTime"},
	"strava.explore_segments":           []string{"bounds"},
	"strava.export_route_gpx":           []string{"routeId"},
	"strava.export_route_tcx":           []string{"routeId"},
	"strava.get_activity":               []string{"activityId"},
	"strava.get_activity_streams":       []string{"activityId", "keys"},
	"strava.get_activity_zones":         []string{"activityId"},
	"strava.get_athlete_stats":          []string{"athleteId"},
	"strava.get_authenticated_athlete":  nil,
	"strava.get_club":                   []string{"clubId"},
	"strava.get_equipment":              []string{"gearId"},
	"strava.get_route":                  []string{"routeId"},
	"strava.get_route_streams":          []string{"routeId"},
	"strava.get_segment":                []string{"segmentId"},
	"strava.get_segment_effort":         []string{"segmentEffortId"},
	"strava.get_segment_effort_streams": []string{"segmentEffortId", "keys"},
	"strava.get_segment_streams":        []string{"segmentId", "keys"},
	"strava.get_upload":                 []string{"uploadId"},
	"strava.get_zones":                  nil,
	"strava.list_activity_comments":     []string{"activityId"},
	"strava.list_activity_kudoers":      []string{"activityId"},
	"strava.list_activity_laps":         []string{"activityId"},
	"strava.list_athlete_activities":    nil,
	"strava.list_athlete_clubs":         nil,
	"strava.list_athlete_routes":        []string{"athleteId"},
	"strava.list_club_activities":       []string{"clubId"},
	"strava.list_club_administrators":   []string{"clubId"},
	"strava.list_club_members":          []string{"clubId"},
	"strava.list_segment_efforts":       []string{"segmentId"},
	"strava.list_starred_segments":      nil,
	"strava.star_segment":               []string{"segmentId", "starred"},
	"strava.update_activity":            []string{"activityId", "activity"},
	"strava.update_athlete":             []string{"weight"},
	"strava.upload_activity":            []string{"file", "dataType"},
}

var stravaRoutes = map[string]StravaRoute{
	"strava.create_activity": {
		Method: "POST",
		Path:   "/create-activity",
		Body:   []string{"name", "sportType", "startDateLocal", "elapsedTime", "type", "description", "distance", "trainer", "commute"},
	},
	"strava.explore_segments": {
		Method: "GET",
		Path:   "/explore-segments",
		Query:  []string{"bounds"},
	},
	"strava.export_route_gpx": {
		Method: "GET",
		Path:   "/export-route-gpx",
		Query:  []string{"routeId"},
	},
	"strava.export_route_tcx": {
		Method: "GET",
		Path:   "/export-route-tcx",
		Query:  []string{"routeId"},
	},
	"strava.get_activity": {
		Method: "GET",
		Path:   "/get-activity",
		Query:  []string{"activityId"},
	},
	"strava.get_activity_streams": {
		Method: "GET",
		Path:   "/get-activity-streams",
		Query:  []string{"activityId", "keys"},
	},
	"strava.get_activity_zones": {
		Method: "GET",
		Path:   "/get-activity-zones",
		Query:  []string{"activityId"},
	},
	"strava.get_athlete_stats": {
		Method: "GET",
		Path:   "/get-athlete-stats",
		Query:  []string{"athleteId"},
	},
	"strava.get_authenticated_athlete": {
		Method: "GET",
		Path:   "/get-authenticated-athlete",
	},
	"strava.get_club": {
		Method: "GET",
		Path:   "/get-club",
		Query:  []string{"clubId"},
	},
	"strava.get_equipment": {
		Method: "GET",
		Path:   "/get-equipment",
		Query:  []string{"gearId"},
	},
	"strava.get_route": {
		Method: "GET",
		Path:   "/get-route",
		Query:  []string{"routeId"},
	},
	"strava.get_route_streams": {
		Method: "GET",
		Path:   "/get-route-streams",
		Query:  []string{"routeId"},
	},
	"strava.get_segment": {
		Method: "GET",
		Path:   "/get-segment",
		Query:  []string{"segmentId"},
	},
	"strava.get_segment_effort": {
		Method: "GET",
		Path:   "/get-segment-effort",
		Query:  []string{"segmentEffortId"},
	},
	"strava.get_segment_effort_streams": {
		Method: "GET",
		Path:   "/get-segment-effort-streams",
		Query:  []string{"segmentEffortId", "keys"},
	},
	"strava.get_segment_streams": {
		Method: "GET",
		Path:   "/get-segment-streams",
		Query:  []string{"segmentId", "keys"},
	},
	"strava.get_upload": {
		Method: "GET",
		Path:   "/get-upload",
		Query:  []string{"uploadId"},
	},
	"strava.get_zones": {
		Method: "GET",
		Path:   "/get-zones",
	},
	"strava.list_activity_comments": {
		Method: "GET",
		Path:   "/list-activity-comments",
		Query:  []string{"activityId", "page", "pageSize"},
	},
	"strava.list_activity_kudoers": {
		Method: "GET",
		Path:   "/list-activity-kudoers",
		Query:  []string{"activityId", "page"},
	},
	"strava.list_activity_laps": {
		Method: "GET",
		Path:   "/list-activity-laps",
		Query:  []string{"activityId"},
	},
	"strava.list_athlete_activities": {
		Method: "GET",
		Path:   "/list-athlete-activities",
		Query:  []string{"page"},
	},
	"strava.list_athlete_clubs": {
		Method: "GET",
		Path:   "/list-athlete-clubs",
		Query:  []string{"page"},
	},
	"strava.list_athlete_routes": {
		Method: "GET",
		Path:   "/list-athlete-routes",
		Query:  []string{"athleteId", "page"},
	},
	"strava.list_club_activities": {
		Method: "GET",
		Path:   "/list-club-activities",
		Query:  []string{"clubId", "page"},
	},
	"strava.list_club_administrators": {
		Method: "GET",
		Path:   "/list-club-administrators",
		Query:  []string{"clubId", "page"},
	},
	"strava.list_club_members": {
		Method: "GET",
		Path:   "/list-club-members",
		Query:  []string{"clubId", "page"},
	},
	"strava.list_segment_efforts": {
		Method: "GET",
		Path:   "/list-segment-efforts",
		Query:  []string{"segmentId", "page"},
	},
	"strava.list_starred_segments": {
		Method: "GET",
		Path:   "/list-starred-segments",
		Query:  []string{"page"},
	},
	"strava.star_segment": {
		Method: "POST",
		Path:   "/star-segment",
		Body:   []string{"segmentId", "starred"},
	},
	"strava.update_activity": {
		Method: "PATCH",
		Path:   "/update-activity",
		Body:   []string{"activityId", "activity"},
	},
	"strava.update_athlete": {
		Method: "PATCH",
		Path:   "/update-athlete",
		Body:   []string{"weight"},
	},
	"strava.upload_activity": {
		Method: "POST",
		Path:   "/upload-activity",
		Body:   []string{"file", "dataType", "name", "description", "trainer", "commute", "externalId"},
	},
}

type StravaExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewStravaExecutor() *StravaExecutor {
	return &StravaExecutor{client: http.DefaultClient, baseURL: stravaAPIBaseURL, tokenURL: "https://www.strava.com/oauth/token"}
}

func (e *StravaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := stravaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Strava")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://www.strava.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Strava", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "refresh_token",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range stravaRequiredFields[req.ActionID] {
		if err := stravaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := stravaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := stravaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := stravaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := stravaBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Strava"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Strava"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Strava"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func stravaBuildBody(input map[string]any, route StravaRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func stravaRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func stravaPathValue(input map[string]any, name string) (string, error) {
	if err := stravaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
