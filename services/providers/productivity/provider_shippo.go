package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	shippoBaseURL    = "https://api.goshippo.com"
	shippoAPIVersion = "2018-02-08"
)

type shippoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShippoExecutor() *shippoExecutor {
	return &shippoExecutor{client: http.DefaultClient, baseURL: shippoBaseURL}
}

func (e *shippoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Shippo", providers.APIKeyHeader("Authorization", "ShippoToken "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	wrapper := ""
	paginated := false

	switch req.ActionID {
	case "shippo.list_addresses", "shippo.list_parcels":
		if req.ActionID == "shippo.list_addresses" {
			path = "/addresses/"
		} else {
			path = "/parcels/"
		}
		paginated = true
		for key, param := range map[string]string{"page": "page", "results": "results"} {
			if n, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(param, strconv.Itoa(n))
			}
		}
	case "shippo.create_address":
		if _, err := providers.ProviderInputString(input, "country"); err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/addresses/"
		wrapper = "address"
		body = providers.ProviderCompactMap(map[string]any{
			"name": input["name"], "company": input["company"], "street1": input["street1"],
			"street2": input["street2"], "street3": input["street3"], "street_no": input["streetNo"],
			"city": input["city"], "state": input["state"], "zip": input["zip"],
			"country": input["country"], "phone": input["phone"], "email": input["email"],
			"is_residential": input["isResidential"], "metadata": input["metadata"], "validate": input["validate"],
		})
	case "shippo.get_address", "shippo.validate_address":
		id, err := providers.ProviderInputString(input, "addressId")
		if err != nil {
			return nil, err
		}
		path = "/addresses/" + providers.JSEncode(id) + "/"
		if req.ActionID == "shippo.validate_address" {
			path += "validate/"
		}
		wrapper = "address"
	case "shippo.create_parcel":
		if _, err := providers.ProviderInputString(input, "weight"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(input, "massUnit"); err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/parcels/"
		wrapper = "parcel"
		body = providers.ProviderCompactMap(map[string]any{
			"length": input["length"], "width": input["width"], "height": input["height"],
			"distance_unit": input["distanceUnit"], "weight": input["weight"], "mass_unit": input["massUnit"],
			"template": input["template"], "metadata": input["metadata"], "extra": input["extra"],
		})
	case "shippo.get_parcel":
		id, err := providers.ProviderInputString(input, "parcelId")
		if err != nil {
			return nil, err
		}
		path = "/parcels/" + providers.JSEncode(id) + "/"
		wrapper = "parcel"
	case "shippo.get_tracking_status":
		carrier, err := providers.ProviderInputString(input, "carrier")
		if err != nil {
			return nil, err
		}
		number, err := providers.ProviderInputString(input, "trackingNumber")
		if err != nil {
			return nil, err
		}
		path = "/tracks/" + providers.JSEncode(carrier) + "/" + providers.JSEncode(number)
		wrapper = "track"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization":      auth.HeaderValue,
		"accept":             "application/json",
		"content-type":       "application/json",
		"shippo-api-version": shippoAPIVersion,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shippoStatusError(status, payload), secret)
	}
	if paginated {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shippo returned an invalid paginated payload.")
		}
		out := map[string]any{}
		for key, value := range record {
			out[key] = value
		}
		out["raw"] = record
		return out, nil
	}
	if wrapper != "" {
		return map[string]any{wrapper: payload}, nil
	}
	return payload, nil
}

func shippoStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
