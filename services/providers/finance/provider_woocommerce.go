package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const woocommerceMaxUploadBytes = 20 << 20

type woocommerceCredential struct {
	StoreURL                     string `json:"storeUrl"`
	ConsumerKey                  string `json:"consumerKey"`
	ConsumerSecret               string `json:"consumerSecret"`
	WordPressUsername            string `json:"wordpressUsername"`
	WordPressApplicationPassword string `json:"wordpressApplicationPassword"`
}

type woocommerceRoute struct {
	Method        string
	Path          string
	Suffix        string
	Query         map[string]string
	IDField       string
	SecondIDField string
	Body          string
	OutputKey     string
	Normalizer    string
}

var woocommerceRoutes = map[string]woocommerceRoute{
	"woocommerce.list_products": {
		Path: "/products", Normalizer: "product", OutputKey: "products",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search", "status": "status", "sku": "sku", "category": "category", "tag": "tag", "featured": "featured", "onSale": "on_sale", "order": "order", "orderBy": "orderby"},
	},
	"woocommerce.get_product":    {Path: "/products", IDField: "productId", Normalizer: "product"},
	"woocommerce.create_product": {Method: http.MethodPost, Path: "/products", Body: "product", Normalizer: "product"},
	"woocommerce.update_product": {Method: http.MethodPut, Path: "/products", IDField: "productId", Body: "product", Normalizer: "product"},
	"woocommerce.list_product_categories": {Path: "/products/categories", Normalizer: "term", OutputKey: "categories",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search", "order": "order", "orderBy": "orderby"}},
	"woocommerce.list_product_tags": {Path: "/products/tags", Normalizer: "term", OutputKey: "tags",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search", "order": "order", "orderBy": "orderby"}},
	"woocommerce.list_product_attributes": {Path: "/products/attributes", Normalizer: "attribute", OutputKey: "attributes"},
	"woocommerce.list_product_attribute_terms": {Path: "/products/attributes", IDField: "attributeId", Suffix: "/terms", Normalizer: "term", OutputKey: "terms",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search"}},
	"woocommerce.list_product_variations": {Path: "/products", IDField: "productId", Suffix: "/variations", Normalizer: "variation", OutputKey: "variations",
		Query: map[string]string{"perPage": "per_page", "page": "page", "sku": "sku"}},
	"woocommerce.get_product_variation":    {Path: "/products", IDField: "productId", SecondIDField: "variationId", Normalizer: "variation"},
	"woocommerce.create_product_variation": {Method: http.MethodPost, Path: "/products", IDField: "productId", Suffix: "/variations", Body: "variation", Normalizer: "variation"},
	"woocommerce.update_product_variation": {Method: http.MethodPut, Path: "/products", IDField: "productId", SecondIDField: "variationId", Body: "variation", Normalizer: "variation"},
	"woocommerce.list_orders": {
		Path: "/orders", Normalizer: "order", OutputKey: "orders",
		Query: map[string]string{"perPage": "per_page", "page": "page", "status": "status", "customer": "customer", "product": "product", "search": "search", "after": "after", "before": "before", "order": "order", "orderBy": "orderby"},
	},
	"woocommerce.get_order":           {Path: "/orders", IDField: "orderId", Normalizer: "order"},
	"woocommerce.create_order":        {Method: http.MethodPost, Path: "/orders", Body: "order", Normalizer: "order"},
	"woocommerce.update_order":        {Method: http.MethodPut, Path: "/orders", IDField: "orderId", Body: "order", Normalizer: "order"},
	"woocommerce.update_order_status": {Method: http.MethodPut, Path: "/orders", IDField: "orderId", Body: "orderStatus", Normalizer: "order"},
	"woocommerce.list_order_notes":    {Path: "/orders", IDField: "orderId", Suffix: "/notes", Normalizer: "note", OutputKey: "notes"},
	"woocommerce.add_order_note":      {Method: http.MethodPost, Path: "/orders", IDField: "orderId", Suffix: "/notes", Body: "orderNote", Normalizer: "note"},
	"woocommerce.list_customers": {Path: "/customers", Normalizer: "customer", OutputKey: "customers",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search", "email": "email", "role": "role", "order": "order", "orderBy": "orderby"}},
	"woocommerce.get_customer": {Path: "/customers", IDField: "customerId", Normalizer: "customer"},
	"woocommerce.list_coupons": {Path: "/coupons", Normalizer: "coupon", OutputKey: "coupons",
		Query: map[string]string{"perPage": "per_page", "page": "page", "search": "search", "code": "code", "order": "order", "orderBy": "orderby"}},
	"woocommerce.get_coupon":    {Path: "/coupons", IDField: "couponId", Normalizer: "coupon"},
	"woocommerce.create_coupon": {Method: http.MethodPost, Path: "/coupons", Body: "coupon", Normalizer: "coupon"},
	"woocommerce.update_coupon": {Method: http.MethodPut, Path: "/coupons", IDField: "couponId", Body: "coupon", Normalizer: "coupon"},
}

type woocommerceExecutor struct {
	client      *http.Client
	baseURL     string
	readTransit providers.TransitReader
}

func NewWooCommerceExecutor(readTransit providers.TransitReader) *woocommerceExecutor {
	return &woocommerceExecutor{client: http.DefaultClient, readTransit: readTransit}
}

func (e *woocommerceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID == "woocommerce.upload_media" {
		return e.uploadMedia(ctx, req)
	}
	route, ok := woocommerceRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, _, err := woocommerceResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	apiBase := e.baseURL
	if apiBase == "" {
		apiBase = credential.StoreURL
	}
	path := route.Path
	if route.IDField != "" {
		id, err := providers.ProviderRequiredInt(req.Input, route.IDField)
		if err != nil {
			return nil, err
		}
		path += "/" + strconv.Itoa(id)
		if route.SecondIDField != "" {
			second, err := providers.ProviderRequiredInt(req.Input, route.SecondIDField)
			if err != nil {
				return nil, err
			}
			path += "/variations/" + strconv.Itoa(second)
		}
	}
	path += route.Suffix

	query := url.Values{}
	for inputKey, queryKey := range route.Query {
		value := req.Input[inputKey]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryKey, typed)
			}
		case bool:
			query.Set(queryKey, strconv.FormatBool(typed))
		case int, int64, float64:
			n, ok := providers.ProviderInteger(value)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", inputKey)
			}
			query.Set(queryKey, strconv.Itoa(n))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar value.", inputKey)
		}
	}

	var body any
	if route.Body != "" {
		body, err = woocommerceBuildBody(route.Body, req.Input)
		if err != nil {
			return nil, err
		}
	}

	requestURL := apiBase + "/wp-json/wc/v3" + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	call := providers.ProviderCall{
		Method: route.Method,
		URL:    requestURL,
		Body:   body,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": woocommerceAuthHeader(credential.ConsumerKey, credential.ConsumerSecret),
		},
		ResponseHeader: &http.Header{},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.ConsumerSecret, credential.WordPressApplicationPassword)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message")
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactAll(woocommerceStatusError(status, message), credential.ConsumerSecret, credential.WordPressApplicationPassword)
	}

	if route.OutputKey != "" {
		var items []any
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "WooCommerce returned an invalid JSON list."), credential.ConsumerSecret)
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			record, _ := item.(map[string]any)
			normalized = append(normalized, woocommerceNormalize(route.Normalizer, record))
		}
		return map[string]any{
			route.OutputKey: normalized,
			"total":         woocommerceHeaderInt(call.ResponseHeader.Get("x-wp-total")),
			"totalPages":    woocommerceHeaderInt(call.ResponseHeader.Get("x-wp-totalpages")),
		}, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "WooCommerce returned invalid JSON."), credential.ConsumerSecret)
	}
	record, _ := payload.(map[string]any)
	return woocommerceNormalize(route.Normalizer, record), nil
}

func woocommerceResolveCredential(raw string) (woocommerceCredential, string, error) {
	var credential woocommerceCredential
	if strings.TrimSpace(raw) == "" {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "The WooCommerce Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "The WooCommerce Connection credential must be a JSON object.")
	}
	storeURL := strings.TrimSpace(credential.StoreURL)
	parsed, err := url.Parse(storeURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "storeUrl must be a valid HTTPS URL.")
	}
	credential.StoreURL = strings.TrimRight(parsed.String(), "/")
	credential.ConsumerKey = strings.TrimSpace(credential.ConsumerKey)
	credential.ConsumerSecret = strings.TrimSpace(credential.ConsumerSecret)
	if credential.ConsumerKey == "" || credential.ConsumerSecret == "" {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "consumerKey and consumerSecret are required.")
	}

	return credential, credential.StoreURL, nil
}

func woocommerceAuthHeader(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func woocommerceStatusError(status int, message string) error {
	if status >= 400 && status <= 404 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func woocommerceHeaderInt(value string) any {
	if value == "" {
		return nil
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return number
}

func woocommerceBuildBody(kind string, input map[string]any) (any, error) {
	compact := func(values map[string]any) map[string]any {
		out := make(map[string]any, len(values))
		for key, value := range values {
			if value != nil {
				out[key] = value
			}
		}
		return out
	}
	pickString := func(record map[string]any, keys map[string]string) map[string]any {
		out := map[string]any{}
		for from, to := range keys {
			if text, ok := record[from].(string); ok && text != "" {
				out[to] = text
			}
		}
		return out
	}
	address := func(value any) (map[string]any, error) {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "address must be an object.")
		}
		return compact(pickString(record, map[string]string{
			"firstName": "first_name", "lastName": "last_name", "company": "company",
			"address1": "address_1", "address2": "address_2", "city": "city", "state": "state",
			"postcode": "postcode", "country": "country", "email": "email", "phone": "phone",
		})), nil
	}
	image := func(value any) (map[string]any, error) {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "image must be an object.")
		}
		out := pickString(record, map[string]string{"src": "src", "name": "name", "alt": "alt"})
		if n, ok := providers.ProviderInteger(record["id"]); ok {
			out["id"] = n
		}
		return compact(out), nil
	}
	objectArray := func(name string) ([]any, error) {
		value := input[name]
		if value == nil {
			return nil, nil
		}
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", name)
		}
		return items, nil
	}

	switch kind {
	case "orderStatus":
		status, err := providers.ProviderInputString(input, "status")
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": status}, nil
	case "orderNote":
		note, err := providers.ProviderInputString(input, "note")
		if err != nil {
			return nil, err
		}
		customerNote := false
		if value, ok := input["customerNote"].(bool); ok {
			customerNote = value
		}
		return map[string]any{"note": note, "customer_note": customerNote}, nil
	case "product", "variation", "order", "coupon":
		fields := map[string]map[string]string{
			"product": {
				"name": "name", "type": "type", "status": "status", "sku": "sku",
				"regularPrice": "regular_price", "salePrice": "sale_price", "description": "description",
				"shortDescription": "short_description", "stockStatus": "stock_status",
			},
			"variation": {
				"sku": "sku", "regularPrice": "regular_price", "salePrice": "sale_price", "stockStatus": "stock_status",
			},
			"order": {
				"status": "status", "currency": "currency", "customerNote": "customer_note",
				"paymentMethod": "payment_method", "paymentMethodTitle": "payment_method_title",
			},
			"coupon": {
				"code": "code", "discountType": "discount_type", "amount": "amount", "description": "description",
				"dateExpires": "date_expires", "minimumAmount": "minimum_amount", "maximumAmount": "maximum_amount",
			},
		}[kind]
		out := pickString(input, fields)
		for from, to := range map[string]string{
			"manageStock": "manage_stock", "setPaid": "set_paid", "individualUse": "individual_use",
			"excludeSaleItems": "exclude_sale_items", "freeShipping": "free_shipping",
		} {
			if b, ok := input[from].(bool); ok {
				out[to] = b
			}
		}
		if n, ok := providers.ProviderInteger(input["stockQuantity"]); ok {
			out["stock_quantity"] = n
		}
		if n, ok := providers.ProviderInteger(input["customerId"]); ok {
			out["customer_id"] = n
		}
		for _, name := range []string{"billing", "shipping"} {
			if value := input[name]; value != nil {
				address, err := address(value)
				if err != nil {
					return nil, err
				}
				out[name] = address
			}
		}
		if kind == "product" || kind == "variation" {
			if value := input["image"]; value != nil {
				image, err := image(value)
				if err != nil {
					return nil, err
				}
				out["image"] = image
			}
		}
		for _, name := range []string{"categories", "tags", "images", "attributes", "lineItems", "couponLines", "shippingLines"} {
			items, err := objectArray(name)
			if err != nil || items == nil {
				if err != nil {
					return nil, err
				}
				continue
			}
			key := map[string]string{
				"lineItems": "line_items", "couponLines": "coupon_lines", "shippingLines": "shipping_lines",
			}[name]
			if key == "" {
				key = name
			}
			converted := make([]any, 0, len(items))
			for _, item := range items {
				record, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain objects.", name)
				}
				switch name {
				case "categories", "tags":
					id, err := providers.ProviderRequiredInt(record, "id")
					if err != nil {
						return nil, err
					}
					converted = append(converted, map[string]any{"id": id})
				case "images":
					value, err := image(record)
					if err != nil {
						return nil, err
					}
					converted = append(converted, value)
				case "attributes":
					if kind == "variation" {
						option, err := providers.ProviderInputString(record, "option")
						if err != nil {
							return nil, err
						}
						variationAttr := pickString(record, map[string]string{"name": "name"})
						if n, ok := providers.ProviderInteger(record["id"]); ok {
							variationAttr["id"] = n
						}
						variationAttr["option"] = option
						converted = append(converted, variationAttr)
					} else {
						attr := pickString(record, map[string]string{"name": "name"})
						if n, ok := providers.ProviderInteger(record["id"]); ok {
							attr["id"] = n
						}
						if n, ok := providers.ProviderInteger(record["position"]); ok {
							attr["position"] = n
						}
						if b, ok := record["visible"].(bool); ok {
							attr["visible"] = b
						}
						if b, ok := record["variation"].(bool); ok {
							attr["variation"] = b
						}
						if options, ok := record["options"].([]any); ok {
							names := make([]string, 0, len(options))
							for _, option := range options {
								names = append(names, fmt.Sprint(option))
							}
							attr["options"] = names
						}
						converted = append(converted, compact(attr))
					}
				case "lineItems":
					id, err := providers.ProviderRequiredInt(record, "productId")
					if err != nil {
						return nil, err
					}
					itemBody := pickString(record, map[string]string{"subtotal": "subtotal", "total": "total"})
					itemBody["product_id"] = id
					if n, ok := providers.ProviderInteger(record["variationId"]); ok {
						itemBody["variation_id"] = n
					}
					if q, ok, err := providers.ProviderOptionalNumber(record, "quantity"); err != nil {
						return nil, err
					} else if ok {
						itemBody["quantity"] = q
					}
					converted = append(converted, compact(itemBody))
				case "couponLines":
					code, err := providers.ProviderInputString(record, "code")
					if err != nil {
						return nil, err
					}
					converted = append(converted, map[string]any{"code": code})
				case "shippingLines":
					ship := pickString(record, map[string]string{"methodId": "method_id", "methodTitle": "method_title", "total": "total"})
					if n, ok := providers.ProviderInteger(record["id"]); ok {
						ship["id"] = n
					}
					converted = append(converted, compact(ship))
				}
			}
			out[key] = converted
		}
		return compact(out), nil
	}

	return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported body type %s", kind)
}

func (e *woocommerceExecutor) uploadMedia(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, _, err := woocommerceResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	storeURL := e.baseURL
	if storeURL == "" {
		storeURL = credential.StoreURL
	}
	username := strings.TrimSpace(credential.WordPressUsername)
	password := strings.TrimSpace(credential.WordPressApplicationPassword)
	if username == "" || password == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "wordpressUsername and wordpressApplicationPassword are required for upload_media.")
	}
	sources := 0
	for _, key := range []string{"file", "fileUrl", "contentBase64"} {
		if req.Input[key] != nil {
			sources++
		}
	}
	if sources != 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of file, fileUrl, or contentBase64 is required.")
	}

	var body []byte
	fileName := providers.ProviderOptionalString(req.Input, "fileName")
	mimeType := providers.ProviderOptionalString(req.Input, "mimeType")
	switch {
	case req.Input["file"] != nil:
		if e.readTransit == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
		}
		record, ok := req.Input["file"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
		}
		fileID, err := strconv.ParseInt(providers.ProviderOptionalString(record, "fileId"), 10, 64)
		if err != nil || fileID < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
		}
		if req.Token == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
		}
		fileRecord, content, err := e.readTransit(ctx, req.Token, fileID)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, password, credential.ConsumerSecret)
		}
		body = content
		if fileName == "" && fileRecord != nil {
			fileName = fileRecord.Filename
		}
		if mimeType == "" && fileRecord != nil && fileRecord.Mime != nil {
			mimeType = *fileRecord.Mime
		}
	case req.Input["fileUrl"] != nil:
		source, err := url.Parse(providers.ProviderOptionalString(req.Input, "fileUrl"))
		if err != nil || (source.Scheme != "http" && source.Scheme != "https") || source.Host == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a valid HTTP or HTTPS URL.")
		}
		if err := providers.CheckPublicProviderTarget(source.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must target a public host.")
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet, URL: source.String(), MaxResponseBytes: woocommerceMaxUploadBytes,
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, password, credential.ConsumerSecret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, "failed to fetch upload source"), password, credential.ConsumerSecret)
		}
		body = raw
	default:
		if fileName == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileName is required for contentBase64 uploads.")
		}
		body, err = base64.StdEncoding.DecodeString(providers.ProviderOptionalString(req.Input, "contentBase64"))
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64.")
		}
	}
	if len(body) > woocommerceMaxUploadBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "upload source exceeds 20 MB.")
	}
	if fileName == "" {
		fileName = "upload"
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	auth := woocommerceAuthHeader(username, password)
	mediaURL := storeURL + "/wp-json/wp/v2/media"
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: mediaURL, RawBody: string(body),
		Headers: map[string]string{
			"accept":              "application/json",
			"authorization":       auth,
			"content-disposition": fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(fileName, `"`, "")),
			"content-type":        mimeType,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, password, credential.ConsumerSecret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message")
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactAll(woocommerceStatusError(status, message), password, credential.ConsumerSecret)
	}
	media, _ := providers.ProviderJSONValue(raw)
	result := woocommerceNormalize("media", woocommerceRecord(media))
	metadataUpdated, metadataError := any(nil), any(nil)
	title := providers.ProviderOptionalString(req.Input, "title")
	altText := providers.ProviderOptionalString(req.Input, "altText")
	if title != "" || altText != "" {
		mediaID, _ := providers.ProviderInteger(result["id"])
		if mediaID < 1 {
			metadataUpdated, metadataError = false, "WordPress media response did not include a valid media ID"
		} else {
			patch := map[string]any{}
			if title != "" {
				patch["title"] = title
			}
			if altText != "" {
				patch["alt_text"] = altText
			}
			patchedRaw, patchedStatus, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
				Method: http.MethodPost, URL: fmt.Sprintf("%s/%d", mediaURL, mediaID), Body: patch,
				Headers: map[string]string{"accept": "application/json", "authorization": auth},
			})
			if err != nil {
				metadataUpdated, metadataError = false, providers.ProviderRedactKey(err.Error(), password, credential.ConsumerSecret)
			} else if patchedStatus < 200 || patchedStatus >= 300 {
				metadataUpdated, metadataError = false, providers.ProviderRedactKey(providers.ProviderJSONErrorMessage(patchedRaw, "message"), password, credential.ConsumerSecret)
			} else {
				patchedValue, _ := providers.ProviderJSONValue(patchedRaw)
				result = woocommerceNormalize("media", woocommerceRecord(patchedValue))
				metadataUpdated = true
			}
		}
	}
	result["metadataUpdated"] = metadataUpdated
	result["metadataError"] = metadataError
	return result, nil
}

func woocommerceRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func woocommerceText(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	return text
}

func woocommerceInt(value any) any {
	n, ok := providers.ProviderInteger(value)
	if !ok {
		return nil
	}
	return n
}

func woocommerceBool(value any) any {
	b, ok := value.(bool)
	if !ok {
		return nil
	}
	return b
}

func woocommerceNormalize(kind string, input map[string]any) map[string]any {
	mapFields := func(fields map[string]string) map[string]any {
		out := map[string]any{}
		for from, to := range fields {
			out[to] = woocommerceText(input[from])
		}
		return out
	}
	address := func(key string) map[string]any {
		record := woocommerceRecord(input[key])
		out := map[string]any{}
		for from, to := range map[string]string{
			"first_name": "firstName", "last_name": "lastName", "company": "company",
			"address_1": "address1", "address_2": "address2", "city": "city", "state": "state",
			"postcode": "postcode", "country": "country", "email": "email", "phone": "phone",
		} {
			out[to] = woocommerceText(record[from])
		}
		return out
	}
	list := func(key, kind string) []any {
		items, _ := input[key].([]any)
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, woocommerceNormalize(kind, woocommerceRecord(item)))
		}
		return out
	}
	switch kind {
	case "product":
		out := mapFields(map[string]string{
			"name": "name", "slug": "slug", "permalink": "permalink", "type": "type", "status": "status",
			"sku": "sku", "price": "price", "regular_price": "regularPrice", "sale_price": "salePrice",
			"stock_status": "stockStatus",
		})
		out["id"] = woocommerceInt(input["id"])
		out["stockQuantity"] = woocommerceInt(input["stock_quantity"])
		out["categories"] = list("categories", "category")
		out["images"] = list("images", "image")
		return out
	case "variation":
		out := mapFields(map[string]string{
			"sku": "sku", "price": "price", "regular_price": "regularPrice", "sale_price": "salePrice",
			"stock_status": "stockStatus",
		})
		out["id"] = woocommerceInt(input["id"])
		out["stockQuantity"] = woocommerceInt(input["stock_quantity"])
		out["attributes"] = list("attributes", "variationAttribute")
		if record := woocommerceRecord(input["image"]); len(record) > 0 {
			out["image"] = woocommerceNormalize("image", record)
		} else {
			out["image"] = nil
		}
		return out
	case "order":
		out := mapFields(map[string]string{
			"number": "number", "status": "status", "currency": "currency", "total": "total",
			"date_created": "dateCreated", "date_modified": "dateModified",
		})
		out["id"] = woocommerceInt(input["id"])
		out["customerId"] = woocommerceInt(input["customer_id"])
		out["billing"] = address("billing")
		out["shipping"] = address("shipping")
		out["lineItems"] = list("line_items", "lineItem")
		return out
	case "customer":
		out := mapFields(map[string]string{
			"email": "email", "first_name": "firstName", "last_name": "lastName", "username": "username",
			"role": "role", "date_created": "dateCreated", "date_modified": "dateModified",
		})
		out["id"] = woocommerceInt(input["id"])
		out["billing"] = address("billing")
		out["shipping"] = address("shipping")
		return out
	case "coupon":
		out := mapFields(map[string]string{
			"code": "code", "amount": "amount", "discount_type": "discountType", "description": "description",
			"date_created": "dateCreated", "date_modified": "dateModified",
		})
		out["id"] = woocommerceInt(input["id"])
		return out
	case "attribute":
		out := mapFields(map[string]string{"name": "name", "slug": "slug", "type": "type", "order_by": "orderBy"})
		out["id"] = woocommerceInt(input["id"])
		out["hasArchives"] = woocommerceBool(input["has_archives"])
		return out
	case "note":
		out := mapFields(map[string]string{"author": "author", "date_created": "dateCreated", "note": "note"})
		out["id"] = woocommerceInt(input["id"])
		if b, ok := input["customer_note"].(bool); ok {
			out["customerNote"] = b
		} else {
			out["customerNote"] = false
		}
		return out
	case "term", "category", "image", "variationAttribute", "lineItem":
		fields := map[string]map[string]string{
			"term":               {"name": "name", "slug": "slug"},
			"category":           {"name": "name", "slug": "slug"},
			"image":              {"src": "src", "name": "name", "alt": "alt"},
			"variationAttribute": {"name": "name", "option": "option"},
			"lineItem":           {"name": "name", "total": "total", "sku": "sku"},
		}[kind]
		out := mapFields(fields)
		out["id"] = woocommerceInt(input["id"])
		if kind == "term" {
			out["count"] = woocommerceInt(input["count"])
		}
		if kind == "lineItem" {
			out["productId"] = woocommerceInt(input["product_id"])
			out["variationId"] = woocommerceInt(input["variation_id"])
			if q, ok := input["quantity"].(float64); ok {
				out["quantity"] = q
			}
		}
		return out
	case "media":
		out := mapFields(map[string]string{"source_url": "sourceUrl", "media_type": "mediaType", "mime_type": "mimeType", "alt_text": "altText"})
		out["id"] = woocommerceInt(input["id"])
		if title := woocommerceRecord(input["title"]); len(title) > 0 {
			out["title"] = woocommerceText(title["rendered"])
		} else {
			out["title"] = woocommerceText(input["title"])
		}
		return out
	}
	return input
}
