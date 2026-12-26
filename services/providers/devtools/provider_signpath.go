package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const signpathAPIBaseURL = "https://app.signpath.io/api/v1"

var signpathUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type signpathExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSignpathExecutor() *signpathExecutor {
	return &signpathExecutor{client: http.DefaultClient, baseURL: signpathAPIBaseURL}
}

type signpathCredential struct {
	apiKey         string
	organizationID string
}

func signpathResolveCredential(credentials string) (signpathCredential, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "SignPath")
	if err != nil {
		return signpathCredential{}, "", err
	}
	var extra struct {
		OrganizationID string `json:"organizationId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return signpathCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The SignPath Connection credential must be JSON with an apiKey and organizationId.")
	}
	organizationID := strings.TrimSpace(extra.OrganizationID)
	if organizationID == "" {
		return signpathCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The SignPath Connection credential needs an organizationId.")
	}
	return signpathCredential{apiKey: apiKey, organizationID: organizationID}, apiKey, nil
}

func (e *signpathExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, secret, err := signpathResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(e.baseURL, "/") + "/" + providers.JSEncode(credential.organizationID)
	headers := map[string]string{
		"accept":        "application/json",
		"Authorization": "Bearer " + credential.apiKey,
		"user-agent":    providers.ProviderUserAgent,
	}

	switch req.ActionID {
	case "signpath.list_signing_policies":
		target := base + "/Cryptoki/MySigningPolicies"
		query := url.Values{}
		for _, key := range []string{"projectSlug", "signingPolicySlug"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, key)); value != "" {
				query.Set(key, value)
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target, Headers: headers})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status >= 400 {
			return nil, providers.ProviderUpstreamError(raw, status, secret, "SignPath")
		}
		object, err := providers.ProviderJSONObject(raw, "SignPath")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		policies, ok := object["signingPolicies"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SignPath signingPolicies response is invalid.")
		}
		return map[string]any{"signingPolicies": policies}, nil

	case "signpath.get_signing_request":
		id, err := providers.ProviderInputString(req.Input, "signingRequestId")
		if err != nil {
			return nil, err
		}
		id = strings.TrimSpace(id)
		if !signpathUUID.MatchString(id) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "signingRequestId must be a valid UUID.")
		}
		target := base + "/SigningRequests/" + providers.JSEncode(id)
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target, Headers: headers})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status >= 400 {
			return nil, providers.ProviderUpstreamError(raw, status, secret, "SignPath")
		}
		object, err := providers.ProviderJSONObject(raw, "SignPath")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		statusText, _ := object["status"].(string)
		workflowStatus, _ := object["workflowStatus"].(string)
		isFinal, ok := object["isFinalStatus"].(bool)
		if statusText == "" || workflowStatus == "" || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SignPath signing request response is missing required fields.")
		}
		request := map[string]any{
			"id":             id,
			"status":         statusText,
			"isFinalStatus":  isFinal,
			"workflowStatus": workflowStatus,
		}
		for _, key := range []string{"description", "projectSlug", "projectName", "artifactConfigurationSlug", "artifactConfigurationName", "signingPolicySlug", "signingPolicyName", "unsignedArtifactLink", "signedArtifactLink"} {
			if value, ok := object[key].(string); ok && value != "" {
				request[key] = value
			}
		}
		for _, key := range []string{"projectId", "artifactConfigurationId", "signingPolicyId"} {
			if value, ok := object[key].(string); ok && signpathUUID.MatchString(value) {
				request[key] = value
			}
		}
		for _, key := range []string{"origin", "parameters"} {
			if value, ok := object[key].(map[string]any); ok {
				request[key] = value
			}
		}
		return map[string]any{"signingRequest": request}, nil

	case "signpath.fast_sign_hash":
		body, err := signpathFastSignHashBody(req.Input)
		if err != nil {
			return nil, err
		}
		target := base + "/SigningRequests/SubmitWithArtifact"
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:    http.MethodPost,
			URL:       target,
			Headers:   headers,
			Multipart: body,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status >= 400 {
			return nil, providers.ProviderUpstreamError(raw, status, secret, "SignPath")
		}
		object, err := providers.ProviderJSONObject(raw, "SignPath")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		out := map[string]any{}
		mapping := map[string]string{
			"SigningRequestId":   "signingRequestId",
			"WebLink":            "webLink",
			"Signature":          "signature",
			"SignatureAlgorithm": "signatureAlgorithm",
			"RsaHashAlgorithm":   "rsaHashAlgorithm",
			"Base64EncodedHash":  "base64EncodedHash",
		}
		for source, target := range mapping {
			if value, ok := object[source].(string); ok && value != "" {
				out[target] = value
			}
		}
		if out["signingRequestId"] == "" || out["webLink"] == "" || out["signature"] == "" || out["signatureAlgorithm"] == "" || out["base64EncodedHash"] == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SignPath fast sign hash response is missing required fields.")
		}
		if metadata, ok := object["Metadata"].(map[string]any); ok {
			out["metadata"] = metadata
		}
		return out, nil

	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func signpathRequiredString(input map[string]any, key string) (string, error) {
	value, err := providers.ProviderInputString(input, key)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
	}
	return value, nil
}

func signpathFastSignHashBody(input map[string]any) (*providers.MultipartBody, error) {
	projectSlug, err := signpathRequiredString(input, "projectSlug")
	if err != nil {
		return nil, err
	}
	signingPolicySlug, err := signpathRequiredString(input, "signingPolicySlug")
	if err != nil {
		return nil, err
	}
	signatureAlgorithm, err := signpathRequiredString(input, "signatureAlgorithm")
	if err != nil {
		return nil, err
	}
	base64Hash, err := signpathRequiredString(input, "base64EncodedHash")
	if err != nil {
		return nil, err
	}
	rsaHashAlgorithm := strings.TrimSpace(providers.ProviderOptionalString(input, "rsaHashAlgorithm"))
	if (signatureAlgorithm == "RsaPkcs1" || signatureAlgorithm == "RsaPss") && rsaHashAlgorithm == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "rsaHashAlgorithm is required for RSA signature algorithms.")
	}
	hashPayload := map[string]any{"SignatureAlgorithm": signatureAlgorithm, "Base64EncodedHash": base64Hash}
	if rsaHashAlgorithm != "" {
		hashPayload["RsaHashAlgorithm"] = rsaHashAlgorithm
	}
	if format := strings.TrimSpace(providers.ProviderOptionalString(input, "ecdsaSignatureFormat")); format != "" {
		hashPayload["EcdsaSignatureFormat"] = format
	}
	if metadata, ok, err := providers.ProviderOptionalObject(input, "metadata"); err != nil {
		return nil, err
	} else if ok {
		hashPayload["Metadata"] = metadata
	}
	encoded, err := json.Marshal(hashPayload)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The SignPath hash payload is invalid.")
	}
	parts := []providers.MultipartPart{
		{Name: "projectSlug", Content: []byte(projectSlug)},
		{Name: "signingPolicySlug", Content: []byte(signingPolicySlug)},
		{Name: "IsFastSigningRequest", Content: []byte("true")},
		{Name: "artifact", FileName: "payload.json", ContentType: "application/json", Content: encoded},
	}
	if description := strings.TrimSpace(providers.ProviderOptionalString(input, "description")); description != "" {
		parts = append(parts, providers.MultipartPart{Name: "description", Content: []byte(description)})
	}
	return &providers.MultipartBody{Parts: parts}, nil
}
