package geo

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

const arcgisOnlineBaseURL = "https://geocode-api.arcgis.com/arcgis/rest/services/World/GeocodeServer"

// arcgisOnlineExecutor implements the ArcGIS World GeocodeServer actions.
type arcgisOnlineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewArcgisOnlineExecutor() *arcgisOnlineExecutor {
	return &arcgisOnlineExecutor{client: http.DefaultClient, baseURL: arcgisOnlineBaseURL}
}

func (e *arcgisOnlineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "arcgis_online.suggest":
		query := url.Values{}
		arcgisSetString(query, "text", req.Input["text"])
		if err := arcgisSetCoordinate(query, "location", req.Input["location"]); err != nil {
			return nil, err
		}
		for name, key := range map[string]string{
			"searchExtent": "searchExtent", "category": "category", "sourceCountry": "sourceCountry",
			"preferredLabelValues": "preferredLabelValues", "countryCode": "countryCode",
		} {
			arcgisSetString(query, key, req.Input[name])
		}
		arcgisSetNumber(query, "maxSuggestions", req.Input["maxSuggestions"])
		arcgisSetBoolean(query, "returnCollections", req.Input["returnCollections"])
		return e.request(ctx, req.Credentials, "/suggest", query)
	case "arcgis_online.find_address_candidates":
		query := url.Values{}
		arcgisSetString(query, "SingleLine", req.Input["singleLine"])
		if err := arcgisSetCoordinate(query, "location", req.Input["location"]); err != nil {
			return nil, err
		}
		for name, key := range map[string]string{
			"searchExtent": "searchExtent", "category": "category", "sourceCountry": "sourceCountry",
			"preferredLabelValues": "preferredLabelValues", "magicKey": "magicKey", "outFields": "outFields",
			"locationType": "locationType",
		} {
			arcgisSetString(query, key, req.Input[name])
		}
		arcgisSetNumber(query, "outSR", req.Input["outSr"])
		arcgisSetNumber(query, "maxLocations", req.Input["maxLocations"])
		arcgisSetBoolean(query, "forStorage", req.Input["forStorage"])
		return e.request(ctx, req.Credentials, "/findAddressCandidates", query)
	case "arcgis_online.reverse_geocode":
		longitude, ok := arcgisNumber(req.Input["longitude"])
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude and latitude must be numbers.")
		}
		latitude, ok := arcgisNumber(req.Input["latitude"])
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude and latitude must be numbers.")
		}
		query := url.Values{}
		query.Set("location", arcgisCoordinate(longitude, latitude))
		arcgisSetNumber(query, "outSR", req.Input["outSr"])
		arcgisSetString(query, "langCode", req.Input["langCode"])
		arcgisSetBoolean(query, "forStorage", req.Input["forStorage"])
		arcgisSetString(query, "featureTypes", req.Input["featureTypes"])
		arcgisSetString(query, "locationType", req.Input["locationType"])
		arcgisSetString(query, "preferredLabelValues", req.Input["preferredLabelValues"])
		arcgisSetString(query, "outFields", req.Input["outFields"])
		arcgisSetBoolean(query, "returnInputLocation", req.Input["returnInputLocation"])
		return e.request(ctx, req.Credentials, "/reverseGeocode", query)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *arcgisOnlineExecutor) request(
	ctx context.Context,
	credentials, path string,
	query url.Values,
) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(credentials, "ArcGIS Online", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	query.Set("f", "json")
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		// Transport errors quote the request URL, which carries the token.
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	var payload any
	if trimmed := strings.TrimSpace(string(raw)); trimmed == "" {
		payload = map[string]any{}
	} else if err := json.Unmarshal(raw, &payload); err != nil {
		payload = map[string]any{"message": trimmed}
	}
	if embedded := arcgisEmbeddedError(payload); embedded != nil {
		return nil, arcgisStatusError(status, embedded)
	}
	if status < 200 || status >= 300 {
		return nil, arcgisStatusError(status, payload)
	}

	return payload, nil
}

func arcgisEmbeddedError(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	embedded, _ := record["error"].(map[string]any)

	return embedded
}

func arcgisStatusError(status int, payload any) error {
	record, _ := payload.(map[string]any)
	message := ""
	if text, ok := record["message"].(string); ok {
		message = text
	} else if text, ok := record["error"].(string); ok {
		message = text
	}
	if message == "" {
		message = "ArcGIS Online request failed with " + strconv.Itoa(status)
	}
	upstreamCode := status
	if code, ok := record["code"].(float64); ok {
		upstreamCode = int(code)
	}
	switch {
	case status == http.StatusTooManyRequests || upstreamCode == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case arcgisCredentialFailure(status, upstreamCode):
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusBadRequest || upstreamCode == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status >= 500:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func arcgisCredentialFailure(status, upstreamCode int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden ||
		upstreamCode == http.StatusUnauthorized || upstreamCode == http.StatusForbidden ||
		upstreamCode == 498 || upstreamCode == 499
}

func arcgisSetString(query url.Values, key string, value any) {
	if text, ok := value.(string); ok && text != "" {
		query.Set(key, text)
	}
}

func arcgisSetNumber(query url.Values, key string, value any) {
	if number, ok := arcgisNumber(value); ok {
		query.Set(key, strconv.FormatFloat(number, 'f', -1, 64))
	}
}

func arcgisNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	default:
		return 0, false
	}
}

func arcgisSetBoolean(query url.Values, key string, value any) {
	if flag, ok := value.(bool); ok {
		query.Set(key, strconv.FormatBool(flag))
	}
}

func arcgisSetCoordinate(query url.Values, key string, value any) error {
	if value == nil {
		return nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "location must be an object.")
	}
	longitude, longitudeOK := arcgisNumber(record["longitude"])
	latitude, latitudeOK := arcgisNumber(record["latitude"])
	if !longitudeOK || !latitudeOK {
		return contract.Errorf(contract.ErrInvalidInput, "longitude and latitude must be numbers.")
	}
	query.Set(key, arcgisCoordinate(longitude, latitude))

	return nil
}

func arcgisCoordinate(longitude, latitude float64) string {
	return strconv.FormatFloat(longitude, 'f', -1, 64) + "," + strconv.FormatFloat(latitude, 'f', -1, 64)
}

// arcgisOnlineProxy forwards caller requests to the geocoding service with the
// connection's ArcGIS API key.
type arcgisOnlineProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewArcgisOnlineProxy() *arcgisOnlineProxy {
	return &arcgisOnlineProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-Esri-Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *arcgisOnlineProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "ArcGIS Online")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": arcgisOnlineBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ArcGIS Online Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
