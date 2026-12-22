package knowledge

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const genderizeBaseURL = "https://api.genderize.io"

type genderizeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGenderizeExecutor() *genderizeExecutor {
	return &genderizeExecutor{client: http.DefaultClient, baseURL: genderizeBaseURL}
}

func (e *genderizeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "genderize.predict_gender":
		return e.predict(ctx, req, false)
	case "genderize.predict_gender_batch":
		return e.predict(ctx, req, true)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *genderizeExecutor) predict(ctx context.Context, req contract.ExecuteRequest, batch bool) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Genderize", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var names []string
	if batch {
		names, err = genderizeInputNames(req.Input)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			query.Add("name[]", name)
		}
	} else {
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		query.Set("name", name)
	}
	if countryID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "country_id")); countryID != "" {
		query.Set("country_id", countryID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload, err := genderizePayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(genderizeErrorMessage(payload, status), auth.QueryValue)
		if status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(genderizeErrorStatus(status), message)
	}

	if !batch {
		return genderizeNormalizePrediction(payload, "predict_gender")
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for predict_gender_batch was not an array.")
	}
	predictions := make([]any, 0, len(items))
	for index, item := range items {
		prediction, err := genderizeNormalizePrediction(item, "predict_gender_batch["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		predictions = append(predictions, prediction)
	}
	if len(predictions) != len(names) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize returned %d predictions for %d names.", len(predictions), len(names))
	}

	return map[string]any{"predictions": predictions}, nil
}

func genderizeInputNames(input map[string]any) ([]string, error) {
	values, ok := input["names"].([]any)
	if !ok || len(values) == 0 || len(values) > 10 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "names must be an array of 1 to 10 non-empty strings.")
	}
	names := make([]string, 0, len(values))
	for _, value := range values {
		name, ok := value.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "names must contain non-empty strings.")
		}
		names = append(names, name)
	}

	return names, nil
}

// genderizePayload decodes the response body, which may be JSON or plain text.
func genderizePayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw), nil
	}

	return payload, nil
}

func genderizeErrorMessage(payload any, status int) string {
	if object, ok := payload.(map[string]any); ok {
		if message, ok := object["error"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return "genderize request failed with " + strconv.Itoa(status)
}

// genderizeErrorStatus maps the provider's documented throttling and input
// statuses onto the runtime's error codes.
func genderizeErrorStatus(status int) int {
	switch status {
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		return http.StatusTooManyRequests
	default:
		return status
	}
}

func genderizeNormalizePrediction(payload any, endpoint string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s was not a JSON object.", endpoint)
	}
	name, ok := record["name"].(string)
	if !ok || strings.TrimSpace(name) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s is missing name.", endpoint)
	}
	probability, ok := record["probability"].(float64)
	if !ok || math.IsNaN(probability) || math.IsInf(probability, 0) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s is missing probability.", endpoint)
	}
	count, ok := record["count"].(float64)
	if !ok || count != math.Trunc(count) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s is missing count.", endpoint)
	}

	var gender any
	switch value := record["gender"].(type) {
	case nil:
		gender = nil
	case string:
		if value != "male" && value != "female" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s has unsupported gender value.", endpoint)
		}
		gender = value
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Genderize response for %s has unsupported gender value.", endpoint)
	}

	result := map[string]any{
		"name":        name,
		"gender":      gender,
		"probability": probability,
		"count":       int(count),
	}
	if countryID, ok := record["country_id"].(string); ok && strings.TrimSpace(countryID) != "" {
		result["country_id"] = countryID
	}

	return result, nil
}
