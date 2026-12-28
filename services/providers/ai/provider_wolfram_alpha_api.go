package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	wolframAlphaAPIBaseURL       = "https://api.wolframalpha.com"
	wolframAlphaRecognizerAPIURL = "https://www.wolframalpha.com/queryrecognizer/query.jsp"
)

type wolframAlphaAPIExecutor struct {
	client        *http.Client
	baseURL       string
	recognizerURL string
}

func NewWolframAlphaApiExecutor() *wolframAlphaAPIExecutor {
	return &wolframAlphaAPIExecutor{
		client:        http.DefaultClient,
		baseURL:       wolframAlphaAPIBaseURL,
		recognizerURL: wolframAlphaRecognizerAPIURL,
	}
}

func (e *wolframAlphaAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "wolfram_alpha_api.get_short_answer", "wolfram_alpha_api.get_spoken_result", "wolfram_alpha_api.validate_query":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Wolfram|Alpha", providers.APIKeyQuery("appid"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "wolfram_alpha_api.get_short_answer", "wolfram_alpha_api.get_spoken_result":
		path := "/v1/result"
		key := "answer"
		if req.ActionID == "wolfram_alpha_api.get_spoken_result" {
			path, key = "/v1/spoken", "result"
		}
		values := url.Values{"i": {query}, "appid": {auth.QueryValue}}
		if units := providers.ProviderOptionalString(input, "units"); units != "" {
			values.Set("units", units)
		}
		if timeout, ok, err := providers.ProviderOptionalInt(input, "timeout"); err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		} else if ok {
			if timeout < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "timeout must be a positive integer.")
			}
			values.Set("timeout", providers.ProviderStringValue(float64(timeout)))
		}
		target := providers.ProviderURL(e.baseURL, path, values)
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     target,
			Headers: providers.ProviderRequestHeaders(auth, nil),
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		text := strings.TrimSpace(string(raw))
		if status < 200 || status >= 300 || wolframAlphaAPIInvalidAppID(text) {
			message := providers.ProviderRedactKey(text, secret)
			if message == "" {
				message = "Wolfram|Alpha request failed."
			}
			if status == 400 || status == 501 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wolfram|Alpha returned an empty response.")
		}
		return map[string]any{"query": query, key: text}, nil

	case "wolfram_alpha_api.validate_query":
		mode := "default"
		if providers.ProviderOptionalString(input, "mode") == "voice" {
			mode = "voice"
		}
		values := url.Values{
			"appid":  {auth.QueryValue},
			"input":  {query},
			"mode":   {mode},
			"output": {"json"},
		}
		payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     providers.ProviderURL(e.recognizerURL, "", values),
			Headers: providers.ProviderRequestHeaders(auth, nil),
		}, "Wolfram|Alpha", secret)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wolfram|Alpha recognizer returned an invalid payload.")
		}
		queries, _ := record["query"].([]any)
		first, _ := queries[0].(map[string]any)
		if first == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Wolfram|Alpha recognizer returned no query result.")
		}
		summaryBox, _ := first["summarybox"].(map[string]any)
		return map[string]any{
			"query":                   query,
			"mode":                    mode,
			"accepted":                wolframAlphaAPIBool(first["accepted"]),
			"domain":                  providers.ProviderNullableString(first["domain"]),
			"timingMs":                providers.ProviderNullableNumber(record["timing"]),
			"resultSignificanceScore": providers.ProviderNullableNumber(first["resultsignificancescore"]),
			"spellingCorrection":      providers.ProviderNullableString(first["spellingCorrection"]),
			"summaryBoxPath":          providers.ProviderNullableString(summaryBox["path"]),
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func wolframAlphaAPIInvalidAppID(text string) bool {
	normalized := strings.ToLower(text)
	return strings.Contains(normalized, "invalid appid") || strings.Contains(normalized, "appid missing")
}

func wolframAlphaAPIBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(typed, "true")
	default:
		return false
	}
}
