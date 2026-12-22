package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const genderapiIOBaseURL = "https://api.genderapi.io"

// genderapiIOExecutor implements the GenderAPI.io gender inference actions.
type genderapiIOExecutor struct {
	client  *http.Client
	baseURL string
}

func newGenderapiIOExecutor() *genderapiIOExecutor {
	return &genderapiIOExecutor{client: http.DefaultClient, baseURL: genderapiIOBaseURL}
}

func (e *genderapiIOExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "GenderAPI.io", apiKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	path := "/api"
	params := url.Values{}
	switch req.ActionID {
	case "genderapi_io.get_gender_by_first_name":
		firstName, err := providerInputString(req.Input, "firstName")
		if err != nil {
			return nil, err
		}
		params.Set("name", firstName)
		genderapiIOSetFlags(params, req.Input, "askToAI", "forceToGenderize")
	case "genderapi_io.get_gender_by_email_address":
		email, err := providerInputString(req.Input, "emailAddress")
		if err != nil {
			return nil, err
		}
		path = "/api/email"
		params.Set("email", email)
		genderapiIOSetFlags(params, req.Input, "askToAI")
	case "genderapi_io.get_gender_by_username":
		username, err := providerInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path = "/api/username"
		params.Set("username", username)
		genderapiIOSetFlags(params, req.Input, "askToAI", "forceToGenderize")
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if country := providerOptionalString(req.Input, "country"); country != "" {
		country = strings.ToUpper(country)
		if len(country) != 2 {
			return nil, runtimeErr(ErrInvalidInput, "country must be a two-letter ISO country code.")
		}
		params.Set("country", country)
	}
	params.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io returned an invalid response.")
	}
	if status < 200 || status >= 300 || object["status"] == false {
		return nil, genderapiIOResponseError(object, status)
	}

	return genderapiIONormalizePrediction(object)
}

func genderapiIOSetFlags(params url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value, ok := input[name].(bool); ok {
			params.Set(name, strconv.FormatBool(value))
		}
	}
}

func genderapiIOResponseError(payload map[string]any, status int) error {
	message, _ := payload["errmsg"].(string)
	if message == "" {
		message = http.StatusText(status)
	}
	lower := strings.ToLower(message)
	errno, _ := payload["errno"].(float64)
	if errno == 94 || strings.Contains(lower, "invalid key") || strings.Contains(lower, "invalid or missing key") {
		return providerStatusError(http.StatusUnauthorized, message)
	}
	if errno == 91 || strings.Contains(lower, "not set") || strings.Contains(lower, "invalid email") || strings.Contains(lower, "invalid country") {
		return providerStatusError(http.StatusBadRequest, message)
	}
	if status == http.StatusPaymentRequired || strings.Contains(lower, "credit") || strings.Contains(lower, "limit") {
		return providerStatusError(http.StatusTooManyRequests, message)
	}

	return providerStatusError(status, message)
}

func genderapiIONormalizePrediction(object map[string]any) (map[string]any, error) {
	q, ok := object["q"].(string)
	if !ok || q == "" {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing q.")
	}
	probability, ok := integerValue(object["probability"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing probability.")
	}
	totalNames, ok := integerValue(object["total_names"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing total_names.")
	}
	usedCredits, ok := integerValue(object["used_credits"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing used_credits.")
	}
	remainingCredits, ok := integerValue(object["remaining_credits"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing remaining_credits.")
	}
	expires, ok := integerValue(object["expires"])
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing expires.")
	}
	duration, ok := object["duration"].(string)
	if !ok || duration == "" {
		return nil, runtimeErr(ErrProviderRequest, "GenderAPI.io response is missing duration.")
	}

	prediction := map[string]any{
		"status":            true,
		"q":                 q,
		"probability":       probability,
		"total_names":       totalNames,
		"used_credits":      usedCredits,
		"remaining_credits": remainingCredits,
		"expires":           expires,
		"duration":          duration,
	}
	if name := stringOrEmpty(object["name"]); name != "" {
		prediction["name"] = name
	}
	if gender, ok := object["gender"]; ok {
		if gender == nil || gender == "male" || gender == "female" {
			prediction["gender"] = gender
		}
	}
	if country := stringOrEmpty(object["country"]); country != "" {
		prediction["country"] = country
	}

	return prediction, nil
}

func integerValue(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return 0, false
	}

	return int(number), true
}
