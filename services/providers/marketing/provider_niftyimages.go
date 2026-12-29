package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const niftyimagesAPIBaseURL = "https://api.niftyimages.com/v1"

type niftyimagesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNiftyimagesExecutor() *niftyimagesExecutor {
	return &niftyimagesExecutor{client: http.DefaultClient, baseURL: niftyimagesAPIBaseURL}
}

var niftyimagesActionNames = map[string]bool{
	"niftyimages.list_images":             true,
	"niftyimages.get_image":               true,
	"niftyimages.get_image_stats":         true,
	"niftyimages.list_widgets":            true,
	"niftyimages.get_widget_stats":        true,
	"niftyimages.list_widget_images":      true,
	"niftyimages.list_widget_users":       true,
	"niftyimages.get_widget_user_stats":   true,
	"niftyimages.list_widget_user_images": true,
}

func (e *niftyimagesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !niftyimagesActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "NiftyImages", providers.APIKeyHeader("ApiKey", ""))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "niftyimages.list_images":
		path = "/Images"
		niftyimagesInt(query, req.Input, "pageSize", "pageNumber")
	case "niftyimages.get_image":
		path = "/Image"
		imageURL, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		query.Set("url", imageURL)
	case "niftyimages.get_image_stats":
		path = "/Images/AllStats"
		niftyimagesDateRange(query, req.Input)
	case "niftyimages.list_widgets":
		path = "/Widgets"
	case "niftyimages.get_widget_stats":
		path = "/Widgets/AllStats"
		niftyimagesDateRange(query, req.Input)
	case "niftyimages.list_widget_images", "niftyimages.list_widget_users":
		widgetKey, err := providers.ProviderInputString(req.Input, "widgetKey")
		if err != nil {
			return nil, err
		}
		path = "/Widgets/" + providers.JSEncode(widgetKey) + "/Images"
		if req.ActionID == "niftyimages.list_widget_users" {
			path = "/Widgets/" + providers.JSEncode(widgetKey) + "/Users"
		}
		niftyimagesDateRange(query, req.Input)
	case "niftyimages.get_widget_user_stats", "niftyimages.list_widget_user_images":
		widgetKey, err := providers.ProviderInputString(req.Input, "widgetKey")
		if err != nil {
			return nil, err
		}
		user, err := providers.ProviderInputString(req.Input, "user")
		if err != nil {
			return nil, err
		}
		path = "/Widgets/" + providers.JSEncode(widgetKey) + "/Users/" + providers.JSEncode(user)
		if req.ActionID == "niftyimages.list_widget_user_images" {
			path = "/Widgets/" + providers.JSEncode(widgetKey) + "/Images/" + providers.JSEncode(user)
		}
		niftyimagesDateRange(query, req.Input)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func niftyimagesInt(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
}

func niftyimagesDateRange(query url.Values, input map[string]any) {
	for _, name := range []string{"startDate", "endDate"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
}
