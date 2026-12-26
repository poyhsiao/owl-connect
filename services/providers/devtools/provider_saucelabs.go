package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type saucelabsCredential struct {
	APIKey string         `json:"apiKey"`
	Values map[string]any `json:"values"`
}

type saucelabsExecutor struct {
	client *http.Client
}

func NewSaucelabsExecutor() *saucelabsExecutor {
	return &saucelabsExecutor{client: http.DefaultClient}
}

func (e *saucelabsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Sauce Labs")
	if err != nil {
		return nil, err
	}
	var credential saucelabsCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sauce Labs Connection credential must be JSON with an apiKey.")
	}
	username := providers.ProviderStringOrEmpty(credential.Values["username"])
	dataCenter := providers.ProviderStringOrEmpty(credential.Values["dataCenter"])
	if username == "" || (dataCenter != "us-west-1" && dataCenter != "us-east-4" && dataCenter != "eu-central-1") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sauce Labs Connection credential needs a username and a valid dataCenter.")
	}
	secret := apiKey
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+apiKey))
	encodedUser := providers.JSEncode(username)
	jobsPath := "/rest/v1/" + encodedUser + "/jobs"

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "saucelabs.list_jobs":
		path = jobsPath
		for _, key := range []string{"limit", "skip", "from", "to"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	case "saucelabs.get_job", "saucelabs.update_job", "saucelabs.list_job_assets":
		jobID, err := providers.ProviderInputString(input, "job_id")
		if err != nil {
			return nil, err
		}
		path = jobsPath + "/" + providers.JSEncode(jobID)
		if req.ActionID == "saucelabs.list_job_assets" {
			path += "/assets"
		} else if req.ActionID == "saucelabs.update_job" {
			method = http.MethodPut
			body = map[string]any{}
			for _, key := range []string{"name", "public"} {
				if value := providers.ProviderOptionalString(input, key); value != "" {
					body[key] = value
				}
			}
			if tags, ok := input["tags"].([]any); ok {
				body["tags"] = tags
			}
			if passed, ok, err := providers.OptionalBool(input, "passed"); err != nil {
				return nil, err
			} else if ok {
				body["passed"] = passed
			}
			if len(body) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "update_job requires at least one field to update.")
			}
		}
	case "saucelabs.list_builds", "saucelabs.get_build", "saucelabs.list_build_jobs":
		source, err := providers.ProviderInputString(input, "build_source")
		if err != nil {
			return nil, err
		}
		path = "/v2/builds/" + providers.JSEncode(source) + "/"
		if req.ActionID != "saucelabs.list_builds" {
			buildID, err := providers.ProviderInputString(input, "build_id")
			if err != nil {
				return nil, err
			}
			path += providers.JSEncode(buildID) + "/"
			if req.ActionID == "saucelabs.list_build_jobs" {
				path += "jobs/"
				for _, key := range []string{"completed", "errored", "failed", "finished", "new", "passed", "public", "queued", "running", "faulty"} {
					if value, ok, err := providers.OptionalBool(input, key); err != nil {
						return nil, err
					} else if ok {
						query.Set(key, sanityBoolString(value))
					}
				}
				if value, ok, err := providers.ProviderOptionalInt(input, "modified_since"); err != nil {
					return nil, err
				} else if ok {
					query.Set("modified_since", strconv.Itoa(value))
				}
			}
		} else {
			for _, key := range []string{"start", "end", "limit", "offset"} {
				if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
					return nil, err
				} else if ok {
					query.Set(key, strconv.Itoa(value))
				}
			}
			for _, key := range []string{"name", "sort"} {
				if value := providers.ProviderOptionalString(input, key); value != "" {
					query.Set(key, value)
				}
			}
			if statuses, ok := input["status"].([]any); ok {
				values := make([]string, 0, len(statuses))
				for _, status := range statuses {
					if text := providers.ProviderStringValue(status); text != "" {
						values = append(values, text)
					}
				}
				if len(values) > 0 {
					query.Set("status", strings.Join(values, ","))
				}
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := "https://api." + dataCenter + ".saucelabs.com" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth, "accept": "application/json"}
	var payload any
	if body != nil {
		headers["content-type"] = "application/json"
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: payload,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(saucelabsUpstreamError(raw, status, secret), secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Sauce Labs")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return saucelabsNormalize(req.ActionID, object)
}

func saucelabsNormalize(action string, payload map[string]any) (any, error) {
	switch action {
	case "saucelabs.list_jobs":
		items, _ := payload["jobs"].([]any)
		return map[string]any{"jobs": items}, nil
	case "saucelabs.get_job", "saucelabs.update_job":
		job, ok := payload["job"].(map[string]any)
		if !ok {
			job = payload
		}
		return map[string]any{"job": job}, nil
	case "saucelabs.list_job_assets":
		assets, ok := payload["assets"].(map[string]any)
		if !ok {
			assets = payload
		}
		return map[string]any{"assets": assets}, nil
	case "saucelabs.list_builds":
		builds, _ := payload["builds"].([]any)
		out := map[string]any{"builds": builds}
		if meta, ok := payload["meta"].(map[string]any); ok {
			out["meta"] = meta
		}
		return out, nil
	case "saucelabs.get_build":
		build, ok := payload["build"].(map[string]any)
		if !ok {
			build = payload
		}
		return map[string]any{"build": build}, nil
	default:
		jobs, _ := payload["jobs"].([]any)
		return map[string]any{"jobs": jobs}, nil
	}
}

func saucelabsUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Sauce Labs request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
