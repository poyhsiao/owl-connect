package knowledge

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vincarioBaseURL = "https://api.vincario.com/3.2"

type vincarioCredential struct {
	APIKey    string `json:"apiKey"`
	SecretKey string `json:"secretKey"`
}

type vincarioDefinition struct {
	ID       string
	Path     string
	VIN      string
	Odometer any
	Unit     string
}

type vincarioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVincarioExecutor() *vincarioExecutor {
	return &vincarioExecutor{client: http.DefaultClient, baseURL: vincarioBaseURL}
}

var vincarioDefinitions = map[string]vincarioDefinition{
	"vincario.get_balance":              {ID: "balance", Path: "balance.json"},
	"vincario.get_vin_decode_info":      {ID: "info", Path: "decode/info/%s.json"},
	"vincario.decode_vin":               {ID: "decode", Path: "decode/%s.json"},
	"vincario.check_stolen":             {ID: "stolen-check", Path: "stolen-check/%s.json"},
	"vincario.get_vehicle_market_value": {ID: "vehicle-market-value", Path: "vehicle-market-value/%s.json"},
}

func (e *vincarioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	definition, ok := vincarioDefinitions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential vincarioCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Vincario Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Vincario Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.SecretKey = strings.TrimSpace(credential.SecretKey)
	if credential.APIKey == "" || credential.SecretKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "apiKey and secretKey are required.")
	}
	if definition.Path != "balance.json" {
		vin, err := providers.ProviderInputString(req.Input, "vin")
		if err != nil {
			return nil, err
		}
		definition.VIN = strings.ToUpper(strings.TrimSpace(vin))
	}
	if req.ActionID == "vincario.get_vehicle_market_value" {
		if value, present, err := providers.ProviderOptionalNumber(req.Input, "odometer"); err != nil {
			return nil, err
		} else if present {
			definition.Odometer = strconv.FormatFloat(value, 'f', -1, 64)
		}
		definition.Unit = providers.ProviderOptionalString(req.Input, "odometerUnit")
	}

	signed := definition.ID + "|" + credential.APIKey + "|" + credential.SecretKey
	if definition.VIN != "" {
		signed = definition.VIN + "|" + signed
	}
	sum := sha1.Sum([]byte(signed))
	checksum := hex.EncodeToString(sum[:])[:10]
	path := definition.Path
	if definition.VIN != "" {
		path = fmt.Sprintf(path, url.PathEscape(definition.VIN))
	}
	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = vincarioBaseURL
	}
	endpoint := base + "/" + url.PathEscape(credential.APIKey) + "/" + checksum + "/" + path
	query := url.Values{}
	if definition.Odometer != nil {
		query.Set("odometer", providers.ProviderStringValue(definition.Odometer))
	}
	if definition.Unit != "" {
		query.Set("odometer_unit", definition.Unit)
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.SecretKey, checksum)
	}
	payload, err := providers.ProviderJSONObject(raw, "Vincario")
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.SecretKey, checksum)
	}
	if status < 200 || status >= 300 || vincarioErrorBool(payload) {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = fmt.Sprintf("Vincario request failed with status %d", status)
		}
		return nil, providers.ProviderRedactAll(vincarioStatusError(status, message), credential.SecretKey, checksum)
	}

	return payload, nil
}

func vincarioErrorBool(record map[string]any) bool {
	failed, _ := record["error"].(bool)

	return failed
}

func vincarioStatusError(status int, message string) error {
	lower := strings.ToLower(strings.TrimSpace(message))
	switch {
	case lower == "unknown api key", lower == "invalid control sum":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case lower == "not recognized", lower == "invalid":
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case lower == "not enough lookups":
		return providers.ProviderStatusError(http.StatusPaymentRequired, message)
	case strings.Contains(lower, "limit of") && strings.Contains(lower, "requests per minute"):
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		if status < 400 {
			status = http.StatusBadGateway
		}
		return providers.ProviderStatusError(status, message)
	}
}
