package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	appStoreServerProdOrigin    = "https://api.storekit.apple.com"
	appStoreServerSandboxOrigin = "https://api.storekit-sandbox.apple.com"
	appStoreServerLabel         = "App Store Server API"
)

type appStoreServerExecutor struct {
	client        *http.Client
	prodOrigin    string
	sandboxOrigin string
	now           func() time.Time
}

func NewAppStoreServerExecutor() *appStoreServerExecutor {
	return &appStoreServerExecutor{
		client:        http.DefaultClient,
		prodOrigin:    appStoreServerProdOrigin,
		sandboxOrigin: appStoreServerSandboxOrigin,
		now:           time.Now,
	}
}

type appStoreServerCredential struct {
	issuerID    string
	keyID       string
	bundleID    string
	privateKey  string
	environment string
}

func readAppStoreServerCredential(credentials string) (appStoreServerCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return appStoreServerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "App Store Server API Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := appStoreServerCredential{
		issuerID:    values["issuerId"],
		keyID:       values["keyId"],
		bundleID:    values["bundleId"],
		privateKey:  strings.ReplaceAll(values["privateKey"], `\n`, "\n"),
		environment: strings.ToLower(values["environment"]),
	}
	if cred.issuerID == "" || cred.keyID == "" || cred.bundleID == "" || !strings.Contains(cred.privateKey, "-----BEGIN PRIVATE KEY-----") {
		return appStoreServerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "App Store Server API Connection credential needs issuerId, keyId, bundleId and a PKCS#8 privateKey.")
	}
	if cred.environment == "" {
		cred.environment = "production"
	}
	if cred.environment != "production" && cred.environment != "sandbox" {
		return appStoreServerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "App Store Server API environment must be production or sandbox.")
	}
	return cred, nil
}

func (e *appStoreServerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readAppStoreServerCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query, body, err := appStoreServerRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	origin := e.prodOrigin
	if cred.environment == "sandbox" {
		origin = e.sandboxOrigin
	}
	target := strings.TrimRight(origin, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	jwt, err := providers.AppleES256JWT(cred.privateKey, cred.keyID, map[string]any{
		"iss": cred.issuerID, "aud": "appstoreconnect-v1", "bid": cred.bundleID,
	}, 600, now)
	if err != nil {
		return nil, err
	}
	secrets := []string{cred.privateKey, strings.ReplaceAll(cred.privateKey, "\n", `\n`), jwt}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + jwt,
		"user-agent":    providers.ProviderUserAgent,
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
	if status < 200 || status >= 300 {
		detail := providers.ProviderJSONErrorMessage(raw, "errorMessage", "message", "detail")
		if detail == "" {
			detail = fmt.Sprintf("%s request failed with HTTP %d", appStoreServerLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{"ok": true}, nil
	}
	return providers.ProviderJSONValue(raw)
}

func appStoreServerRoute(actionID string, input map[string]any) (method, path string, query url.Values, body any, err error) {
	query = url.Values{}
	name := strings.TrimPrefix(actionID, "app_store_server.")
	required := func(field string) (string, error) {
		return providers.ProviderInputString(input, field)
	}
	pathID := func(prefix, field string) (string, error) {
		id, err := required(field)
		if err != nil {
			return "", err
		}
		return prefix + "/" + url.PathEscape(id), nil
	}
	switch name {
	case "get_transaction_info":
		path, err = pathID("/inApps/v1/transactions", "transactionId")
	case "get_app_transaction_info":
		transactionID, err := required("transactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/inApps/v1/transactions/" + url.PathEscape(transactionID) + "/appTransaction"
	case "get_transaction_history":
		path, err = pathID("/inApps/v2/history", "transactionId")
		appStoreServerCopyQuery(query, input, map[string]string{"revision": "revision", "startDate": "startDate", "endDate": "endDate"})
	case "look_up_order_id":
		path, err = pathID("/inApps/v1/lookup", "orderId")
	case "set_app_account_token":
		originalID, err := required("originalTransactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		token, err := required("appAccountToken")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path, body = http.MethodPut, "/inApps/v1/transactions/"+url.PathEscape(originalID)+"/appAccountToken", map[string]any{"appAccountToken": token}
	case "finish_transaction":
		transactionID, err := required("transactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPost, "/inApps/v1/transactions/"+url.PathEscape(transactionID)+"/finish"
	case "get_all_subscription_statuses":
		path, err = pathID("/inApps/v1/subscriptions", "transactionId")
		if statuses, ok, err := providers.ProviderStringList(input, "statuses"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			query["status"] = statuses
		}
	case "extend_subscription_renewal_date":
		originalID, err := required("originalTransactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPut, "/inApps/v1/subscriptions/extend/"+url.PathEscape(originalID)
		body = appStoreServerPick(input, "extendByDays", "extendReasonCode", "requestIdentifier")
	case "extend_renewal_date_for_all_active_subscribers":
		method, path = http.MethodPost, "/inApps/v1/subscriptions/extend/mass"
		body = appStoreServerPick(input, "productId", "extendByDays", "extendReasonCode", "requestIdentifier", "storefrontCountryCodes")
	case "get_subscription_renewal_date_extension_status":
		productID, err := required("productId")
		if err != nil {
			return "", "", nil, nil, err
		}
		requestID, err := required("requestIdentifier")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/inApps/v1/subscriptions/extend/" + url.PathEscape(productID) + "/" + url.PathEscape(requestID)
	case "get_refund_history":
		path, err = pathID("/inApps/v2/refund/lookup", "transactionId")
		appStoreServerCopyQuery(query, input, map[string]string{"revision": "revision"})
	case "send_consumption_information":
		transactionID, err := required("transactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPut, "/inApps/v2/transactions/"+url.PathEscape(transactionID)+"/consumption"
		body = appStoreServerPick(input, "customerConsented", "consumptionStatus", "platform", "sampleContentProvided", "deliveryStatus", "appAccountToken", "accountTenure", "consumptionPercentage", "lifetimeDollarsRefunded", "lifetimeDollarsPurchased", "playTime", "userStatus", "refundPreference")
	case "send_consumption_information_v1":
		transactionID, err := required("transactionId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPut, "/inApps/v1/transactions/consumption/"+url.PathEscape(transactionID)
		body = appStoreServerPick(input, "customerConsented", "sampleContentProvided", "deliveryStatus", "appAccountToken", "accountTenure", "consumptionStatus", "platform", "playTime", "lifetimeDollarsPurchased", "lifetimeDollarsRefunded", "userStatus", "refundPreference")
	case "request_test_notification":
		method, path = http.MethodPost, "/inApps/v1/notifications/test"
	case "get_test_notification_status":
		path, err = pathID("/inApps/v1/notifications/test", "testNotificationToken")
	case "get_notification_history":
		path = "/inApps/v2/notifications"
		appStoreServerCopyQuery(query, input, map[string]string{
			"startDate": "startDate", "endDate": "endDate", "notificationType": "notificationType",
			"notificationSubtype": "notificationSubtype", "transactionId": "transactionId",
			"onlyFailures": "onlyFailures", "paginationToken": "paginationToken",
		})
	case "get_retention_image_list":
		path = "/inApps/v1/retention/images"
	case "delete_retention_image":
		imageID, err := required("imageIdentifier")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodDelete, "/inApps/v1/retention/images/"+url.PathEscape(imageID)
	case "get_retention_message_list":
		path = "/inApps/v1/retention/messages"
	case "delete_retention_message":
		messageID, err := required("messageIdentifier")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodDelete, "/inApps/v1/retention/messages/"+url.PathEscape(messageID)
	case "configure_default_retention_message":
		productID, err := required("productId")
		if err != nil {
			return "", "", nil, nil, err
		}
		locale, err := required("locale")
		if err != nil {
			return "", "", nil, nil, err
		}
		messageID, err := required("messageIdentifier")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodPut, "/inApps/v1/retention/defaultMessage/"+url.PathEscape(productID)+"/"+url.PathEscape(locale)
		body = map[string]any{"messageIdentifier": messageID}
	case "get_default_retention_message":
		productID, err := required("productId")
		if err != nil {
			return "", "", nil, nil, err
		}
		locale, err := required("locale")
		if err != nil {
			return "", "", nil, nil, err
		}
		path = "/inApps/v1/retention/defaultMessage/" + url.PathEscape(productID) + "/" + url.PathEscape(locale)
	case "delete_default_retention_message":
		productID, err := required("productId")
		if err != nil {
			return "", "", nil, nil, err
		}
		locale, err := required("locale")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path = http.MethodDelete, "/inApps/v1/retention/defaultMessage/"+url.PathEscape(productID)+"/"+url.PathEscape(locale)
	case "configure_retention_realtime_url":
		realtimeURL, err := required("realtimeUrl")
		if err != nil {
			return "", "", nil, nil, err
		}
		method, path, body = http.MethodPut, "/inApps/v1/retention/realtimeUrl", map[string]any{"realtimeUrl": realtimeURL}
	case "get_retention_realtime_url":
		path = "/inApps/v1/retention/realtimeUrl"
	case "delete_retention_realtime_url":
		method, path = http.MethodDelete, "/inApps/v1/retention/realtimeUrl"
	case "get_retention_performance_test_results":
		path, err = pathID("/inApps/v1/retention/performanceTestResults", "requestId")
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	if err != nil {
		return "", "", nil, nil, err
	}
	if method == "" {
		method = http.MethodGet
	}
	return method, path, query, body, nil
}

func appStoreServerCopyQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value := providers.ProviderOptionalString(input, inputKey)
		if value != "" {
			query.Set(queryKey, value)
		}
	}
}

func appStoreServerPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}
	return out
}
