package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const weixinStoreAPIURL = "https://api.weixin.qq.com"

type weixinStoreCredential struct {
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"`
}

type weixinStoreRoute struct {
	Method string
	Path   string
	Query  map[string]string
	Body   string
	Upload string
}

var weixinStoreRoutes = map[string]weixinStoreRoute{
	"weixin_store.list_league_promoter_products":  {Method: http.MethodPost, Path: "/channels/ec/league/talent/getproductdatalist", Body: "league_promoter_products"},
	"weixin_store.list_product_promotion_talents": {Method: http.MethodPost, Path: "/channels/ec/league/promotion/talent/list", Body: "promotion_talents"},
	"weixin_store.get_product_audit_strategy":     {Method: http.MethodPost, Path: "/channels/ec/product/auditstrategy/get", Body: "empty"},
	"weixin_store.list_product_promotion_plans":   {Method: http.MethodPost, Path: "/channels/ec/league/promotion/plan/list", Body: "promotion_plans"},
	"weixin_store.list_league_products":           {Method: http.MethodPost, Path: "/channels/ec/league/item/list/get", Body: "league_products"},
	"weixin_store.get_league_plan":                {Method: http.MethodPost, Path: "/channels/ec/league/item/get", Body: "league_plan"},
	"weixin_store.invite_league_promoter":         {Method: http.MethodPost, Path: "/channels/ec/league/promoter/add", Body: "invite_promoter"},
	"weixin_store.update_league_plan":             {Method: http.MethodPost, Path: "/channels/ec/league/item/upd", Body: "update_league_plan"},
	"weixin_store.list_league_promoters":          {Method: http.MethodPost, Path: "/channels/ec/league/promoter/list/get", Body: "league_promoters"},
	"weixin_store.get_league_promoter":            {Method: http.MethodPost, Path: "/channels/ec/league/promoter/get", Body: "get_league_promoter"},
	"weixin_store.get_compass_product_data":       {Method: http.MethodPost, Path: "/channels/ec/compass/shop/product/data/get", Body: "compass_product_data"},
	"weixin_store.get_product_restricted_info":    {Method: http.MethodPost, Path: "/channels/ec/product/getproductrestrictedinfo", Body: "restricted_info"},
	"weixin_store.upload_qualification_image":     {Method: http.MethodPost, Path: "/shop/ec/basics/qualification/upload", Upload: "qualification"},
	"weixin_store.upload_image":                   {Method: http.MethodPost, Path: "/shop/ec/basics/img/upload", Body: "upload_image", Upload: "image"},
	"weixin_store.get_shop_info":                  {Method: http.MethodGet, Path: "/channels/ec/basics/info/get"},
	"weixin_store.list_categories":                {Method: http.MethodPost, Path: "/shop/ec/category/all", Body: "empty"},
	"weixin_store.get_category":                   {Method: http.MethodPost, Path: "/shop/ec/category/detail", Body: "cat_id"},
	"weixin_store.apply_category":                 {Method: http.MethodPost, Path: "/channels/ec/category/add", Body: "apply_category"},
	"weixin_store.get_category_application":       {Method: http.MethodPost, Path: "/shop/ec/category/getbizcatflowdetail", Body: "audit_id"},
	"weixin_store.list_category_permissions":      {Method: http.MethodPost, Path: "/shop/ec/category/get_category_relation_list", Body: "category_permissions"},
	"weixin_store.precheck_product_category":      {Method: http.MethodPost, Path: "/channels/ec/product/categoryprecheck", Body: "precheck_category"},
	"weixin_store.get_category_product_rule":      {Method: http.MethodPost, Path: "/shop/ec/category/getcategoryproductrule", Body: "category_rule"},
	"weixin_store.list_valid_brands":              {Method: http.MethodPost, Path: "/channels/ec/brand/valid/list/get", Body: "valid_brands"},
	"weixin_store.add_product":                    {Method: http.MethodPost, Path: "/channels/ec/product/add", Body: "product"},
	"weixin_store.update_product":                 {Method: http.MethodPost, Path: "/channels/ec/product/update", Body: "product_update"},
	"weixin_store.get_product":                    {Method: http.MethodPost, Path: "/channels/ec/product/get", Body: "get_product"},
	"weixin_store.list_products":                  {Method: http.MethodPost, Path: "/channels/ec/product/list/get", Body: "list_products"},
	"weixin_store.listing_product":                {Method: http.MethodPost, Path: "/channels/ec/product/listing", Body: "product_id"},
	"weixin_store.delisting_product":              {Method: http.MethodPost, Path: "/channels/ec/product/delisting", Body: "product_id"},
	"weixin_store.delete_product":                 {Method: http.MethodPost, Path: "/channels/ec/product/delete", Body: "product_id"},
	"weixin_store.update_product_stock":           {Method: http.MethodPost, Path: "/channels/ec/product/stock/update", Body: "product_stock"},
	"weixin_store.list_orders":                    {Method: http.MethodPost, Path: "/channels/ec/order/list/get", Body: "list_orders"},
	"weixin_store.get_order":                      {Method: http.MethodPost, Path: "/channels/ec/order/get", Body: "order_id"},
	"weixin_store.update_order_merchant_notes":    {Method: http.MethodPost, Path: "/channels/ec/order/merchantnotes/update", Body: "merchant_notes"},
	"weixin_store.send_delivery":                  {Method: http.MethodPost, Path: "/channels/ec/order/delivery/send", Body: "send_delivery"},
	"weixin_store.list_delivery_companies":        {Method: http.MethodPost, Path: "/channels/ec/order/deliverycompanylist/new/get", Body: "delivery_companies"},
	"weixin_store.list_freight_templates":         {Method: http.MethodPost, Path: "/channels/ec/merchant/getfreighttemplatelist", Body: "offset_limit"},
	"weixin_store.get_freight_template":           {Method: http.MethodPost, Path: "/channels/ec/merchant/getfreighttemplatedetail", Body: "template_id"},
	"weixin_store.list_addresses":                 {Method: http.MethodPost, Path: "/channels/ec/merchant/address/list", Body: "offset_limit"},
	"weixin_store.get_address":                    {Method: http.MethodPost, Path: "/channels/ec/merchant/address/get", Body: "address_id"},
	"weixin_store.list_aftersale_orders":          {Method: http.MethodPost, Path: "/channels/ec/aftersale/getaftersalelist", Body: "list_aftersales"},
	"weixin_store.get_aftersale_order":            {Method: http.MethodPost, Path: "/channels/ec/aftersale/getaftersaleorder", Body: "aftersale_order_id"},
	"weixin_store.accept_aftersale":               {Method: http.MethodPost, Path: "/channels/ec/aftersale/acceptapply", Body: "accept_aftersale"},
	"weixin_store.reject_aftersale":               {Method: http.MethodPost, Path: "/channels/ec/aftersale/rejectapply", Body: "reject_aftersale"},
}

var weixinStoreProductFields = map[string]string{
	"headImgs": "head_imgs", "catsV2": "cats_v2", "deliverMethod": "deliver_method",
	"deliverAcctType": "deliver_acct_type", "extraService": "extra_service",
	"outProductId": "out_product_id", "descInfo": "desc_info", "brandId": "brand_id",
	"expressInfo": "express_info", "aftersaleDesc": "aftersale_desc",
	"limitedInfo": "limited_info", "sizeChart": "size_chart",
}

var weixinStoreDeliveryFields = map[string]string{
	"deliverType": "deliver_type", "waybillId": "waybill_id",
	"deliveryId": "delivery_id", "courseInfo": "course_info", "snInfo": "sn_info",
}

var weixinStoreDeliveryProductFields = map[string]string{
	"productId": "product_id", "skuId": "sku_id", "productCnt": "product_cnt",
}

type weixinStoreExecutor struct {
	client      *http.Client
	baseURL     string
	readTransit providers.TransitReader
	token       string
}

func NewWeixinStoreExecutor(readTransit providers.TransitReader) *weixinStoreExecutor {
	return &weixinStoreExecutor{client: http.DefaultClient, readTransit: readTransit}
}

func (e *weixinStoreExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := weixinStoreRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := weixinStoreReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = weixinStoreAPIURL
	}

	var body any
	var multipart *providers.MultipartBody
	query := url.Values{}
	for queryKey, inputKey := range route.Query {
		value, err := providers.ProviderInputString(req.Input, inputKey)
		if err != nil {
			return nil, err
		}
		query.Set(queryKey, value)
	}
	switch route.Upload {
	case "qualification":
		multipart, err = e.uploadFile(ctx, req, credential, 2<<20)
		if err != nil {
			return nil, err
		}
	case "image":
		if req.Input["imageUrl"] != nil {
			if req.Input["file"] != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of imageUrl and file is required.")
			}
			body, err = weixinStoreBuildBody(route, req.Input, credential)
			if err != nil {
				return nil, err
			}
			query.Set("upload_type", "1")
			query.Set("resp_type", "1")
		} else {
			multipart, err = e.uploadFile(ctx, req, credential, 10<<20)
			if err != nil {
				return nil, err
			}
			width, err := providers.ProviderRequiredInt(req.Input, "width")
			if err != nil {
				return nil, err
			}
			height, err := providers.ProviderRequiredInt(req.Input, "height")
			if err != nil {
				return nil, err
			}
			query.Set("upload_type", "0")
			query.Set("resp_type", "1")
			query.Set("width", strconv.Itoa(width))
			query.Set("height", strconv.Itoa(height))
		}
	default:
		body, err = weixinStoreBuildBody(route, req.Input, credential)
		if err != nil {
			return nil, err
		}
	}

	token, err := e.tokenFor(ctx, client, base, credential, false)
	if err != nil {
		return nil, err
	}
	raw, status, err := weixinStoreCall(ctx, client, base, route, token, query, body, multipart)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
	}
	record, err, tokenInvalid := weixinStoreResolve(raw, status)
	if tokenInvalid {
		token, err = e.tokenFor(ctx, client, base, credential, true)
		if err != nil {
			return nil, err
		}
		raw, status, err = weixinStoreCall(ctx, client, base, route, token, query, body, multipart)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
		}
		record, err, _ = weixinStoreResolve(raw, status)
	}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AppSecret, token)
	}
	delete(record, "errcode")
	delete(record, "errmsg")
	return record, nil
}

func weixinStoreReadCredential(raw string) (weixinStoreCredential, error) {
	var credential weixinStoreCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeChat Store Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeChat Store Connection credential must be a JSON object.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	credential.AppSecret = strings.TrimSpace(credential.AppSecret)
	if credential.AppID == "" || credential.AppSecret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "appId and appSecret are required.")
	}
	return credential, nil
}

func (e *weixinStoreExecutor) tokenFor(ctx context.Context, client *http.Client, base string, credential weixinStoreCredential, forceRefresh bool) (string, error) {
	if e.token != "" && !forceRefresh {
		return e.token, nil
	}
	encoded, _ := json.Marshal(map[string]any{
		"grant_type": "client_credential", "appid": credential.AppID,
		"secret": credential.AppSecret, "force_refresh": forceRefresh,
	})
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: base + "/cgi-bin/stable_token", RawBody: string(encoded),
		Headers: map[string]string{"content-type": "application/json"},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, credential.AppSecret)
	}
	value, _ := providers.ProviderJSONValue(raw)
	object, _ := value.(map[string]any)
	if status >= 400 || weixinStoreErrcode(object) != 0 {
		return "", providers.ProviderRedactError(weixinStoreStatusError(status, object), credential.AppSecret)
	}
	token, _ := object["access_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "WeChat stable_token response is missing access_token.")
	}
	e.token = token
	return token, nil
}

func weixinStoreCall(ctx context.Context, client *http.Client, base string, route weixinStoreRoute, token string, query url.Values, body any, multipart *providers.MultipartBody) ([]byte, int, error) {
	requestURL := base + route.Path
	query.Set("access_token", token)
	requestURL += "?" + query.Encode()
	return providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: route.Method, URL: requestURL, Body: body, Multipart: multipart,
		MaxResponseBytes: 10 << 20, Timeout: 120 * time.Second,
	})
}

func weixinStoreErrcode(object map[string]any) int {
	if object == nil {
		return 0
	}
	code, _ := providers.ProviderInteger(object["errcode"])
	return code
}

func weixinStoreResolve(raw []byte, status int) (map[string]any, error, bool) {
	value, _ := providers.ProviderJSONValue(raw)
	object, _ := value.(map[string]any)
	code := weixinStoreErrcode(object)
	if code == 40001 || code == 40014 || code == 42001 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeChat access token expired."), true
	}
	if status >= 400 || (object != nil && code != 0) {
		return nil, weixinStoreStatusError(status, object), false
	}
	if object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeChat returned an invalid JSON response."), false
	}
	return object, nil, false
}

func weixinStoreStatusError(status int, object map[string]any) error {
	code := weixinStoreErrcode(object)
	errmsg, _ := object["errmsg"].(string)
	message := fmt.Sprintf("WeChat API error %d: %s", code, errmsg)
	if code == 0 {
		message = http.StatusText(status)
		if errmsg != "" {
			message = errmsg
		}
	}
	if status == 403 && code == 0 {
		message += ". Add this runtime's public egress IP to the WeChat Store IP whitelist and try again."
	}
	switch {
	case status == http.StatusTooManyRequests || code == 45009 || code == 45011 || code == 10020510 || code == 10023002:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case code == 48001 || code == 10023007 || code == 10023114 || code == 10023115:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
	case code == 10023003 || code == 10023004 || code == 10023006:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case code == 10023103:
		return contract.Errorf(contract.ErrInvalidInput, "The WeChat Store product is not published: %s", message)
	case (code >= 40000 && code < 50000) || code == 10020501 || code == 10020502 || code == 10020503 || code == 10020504 || code == 10020505:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func (e *weixinStoreExecutor) uploadFile(ctx context.Context, req contract.ExecuteRequest, credential weixinStoreCredential, maxBytes int64) (*providers.MultipartBody, error) {
	if e.readTransit == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads are not configured.")
	}
	file, ok := req.Input["file"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
	}
	id, err := strconv.ParseInt(providers.ProviderOptionalString(file, "fileId"), 10, 64)
	if err != nil || id < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileId must be a positive integer.")
	}
	if req.Token == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
	}
	record, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AppSecret)
	}
	if int64(len(content)) > maxBytes {
		return nil, contract.Errorf(contract.ErrInvalidInput, "file exceeds upload size limit.")
	}
	name := providers.ProviderOptionalString(file, "name")
	if name == "" && record != nil {
		name = record.Filename
	}
	if name == "" {
		name = "image"
	}
	mime := providers.ProviderOptionalString(file, "mimeType")
	if mime == "" && record != nil && record.Mime != nil {
		mime = *record.Mime
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	return &providers.MultipartBody{Parts: []providers.MultipartPart{{
		Name: "media", FileName: name, ContentType: mime, Content: content,
	}}}, nil
}

func weixinStoreMapKeys(input map[string]any, fields map[string]string) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		name := key
		if mapped, ok := fields[key]; ok {
			name = mapped
		}
		out[name] = value
	}
	return out
}

func weixinStoreBuildBody(route weixinStoreRoute, input map[string]any, credential weixinStoreCredential) (any, error) {
	compact := func(values map[string]any) map[string]any {
		out := make(map[string]any, len(values))
		for key, value := range values {
			if value != nil {
				out[key] = value
			}
		}
		return out
	}
	positive := func(name string) (int, bool, error) {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil || !ok {
			return 0, false, err
		}
		if value < 1 {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
		}
		return value, true, nil
	}
	requiredPositive := func(name string) (int, error) {
		value, ok, err := positive(name)
		if err != nil || !ok {
			return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
		}
		return value, nil
	}
	bounded := func(name string, min, max int) (int, bool, error) {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil || !ok {
			return 0, false, err
		}
		if value < min || value > max {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer between %d and %d.", name, min, max)
		}
		return value, true, nil
	}
	idString := func(name string) (string, error) {
		if text, ok := input[name].(string); ok && text != "" {
			return text, nil
		}
		if n, ok := providers.ProviderInteger(input[name]); ok {
			return strconv.Itoa(n), nil
		}
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string or an integer.", name)
	}
	pageSize := func(max, fallback int) int {
		value, ok, err := bounded("pageSize", 1, max)
		if err != nil || !ok {
			return fallback
		}
		return value
	}
	offsetLimit := func() map[string]any {
		out := map[string]any{"offset": 0, "limit": 10}
		if n, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok {
			if n < 0 {
				return nil
			}
			out["offset"] = n
		}
		if n, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
			if n < 1 {
				return nil
			}
			out["limit"] = n
		}
		return out
	}
	timeRanges := func(maxSpan int, label string) (map[string]any, map[string]any, error) {
		readPair := func(startKey, endKey string) (map[string]any, error) {
			start, hasStart, err := providers.ProviderOptionalInt(input, startKey)
			if err != nil {
				return nil, err
			}
			end, hasEnd, err := providers.ProviderOptionalInt(input, endKey)
			if err != nil {
				return nil, err
			}
			if !hasStart && !hasEnd {
				return nil, nil
			}
			if !hasStart || !hasEnd || start <= 0 || end <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s and %s must be set to Unix timestamps in seconds.", startKey, endKey)
			}
			if end < start {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be on or after %s.", endKey, startKey)
			}
			if end-start > maxSpan {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s and %s may span at most %s.", startKey, endKey, label)
			}
			return map[string]any{"start_time": start, "end_time": end}, nil
		}
		create, err := readPair("createTimeStart", "createTimeEnd")
		if err != nil {
			return nil, nil, err
		}
		update, err := readPair("updateTimeStart", "updateTimeEnd")
		if err != nil {
			return nil, nil, err
		}
		if create == nil && update == nil {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "at least one of the creation and update time ranges is required.")
		}
		return create, update, nil
	}
	requiredObjectArray := func(name string) ([]any, error) {
		items, ok := input[name].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", name)
		}
		return items, nil
	}

	switch route.Body {
	case "empty":
		return map[string]any{}, nil
	case "league_promoter_products":
		talentAppid, err := providers.ProviderInputString(input, "talentAppid")
		if err != nil {
			return nil, err
		}
		dataType, err := requiredPositive("dataType")
		if err != nil || (dataType != 1 && dataType != 2) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "dataType must be 1 or 2.")
		}
		pageIndex := 1
		if value, ok, err := positive("pageIndex"); err != nil {
			return nil, err
		} else if ok {
			pageIndex = value
		}
		return map[string]any{"talent_appid": talentAppid, "get_data_type": dataType, "page_index": pageIndex, "page_size": pageSize(20, 20)}, nil
	case "promotion_talents":
		productID, err := requiredPositive("productId")
		if err != nil {
			return nil, err
		}
		planID, err := requiredPositive("promotionPlanId")
		if err != nil {
			return nil, err
		}
		out := compact(map[string]any{"product_id": productID, "promotion_plan_id": planID, "page_index": 1, "page_size": pageSize(10, 10)})
		if v, ok, err := positive("pageIndex"); err != nil {
			return nil, err
		} else if ok {
			out["page_index"] = v
		}
		if v, ok := input["talentAppid"].(string); ok {
			out["talent_appid"] = v
		}
		return out, nil
	case "promotion_plans":
		productID, err := requiredPositive("productId")
		if err != nil {
			return nil, err
		}
		out := compact(map[string]any{"product_id": productID, "page_index": 1, "page_size": pageSize(20, 20)})
		if v, ok, err := positive("pageIndex"); err != nil {
			return nil, err
		} else if ok {
			out["page_index"] = v
		}
		if v, ok, err := bounded("promotionPlanType", 100, 300); err != nil {
			return nil, err
		} else if ok {
			if v != 100 && v != 200 && v != 300 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "promotionPlanType must be 100, 200 or 300.")
			}
			out["promotion_plan_type"] = v
		}
		return out, nil
	case "league_products":
		out := map[string]any{"page_index": 1, "page_size": pageSize(100, 20)}
		if v, ok, err := positive("pageIndex"); err != nil {
			return nil, err
		} else if ok {
			out["page_index"] = v
		}
		if v, ok, err := positive("productId"); err != nil {
			return nil, err
		} else if ok {
			out["product_id"] = v
		}
		if out["page_index"].(int)*out["page_size"].(int) > 5000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize multiplied by pageIndex cannot exceed 5000.")
		}
		if b, ok := input["needTotalNum"].(bool); ok {
			out["need_total_num"] = b
		}
		return out, nil
	case "league_plan":
		typ, err := requiredPositive("type")
		if err != nil || (typ != 100 && typ != 300) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type must be 100 or 300.")
		}
		productID, err := requiredPositive("productId")
		if err != nil {
			return nil, err
		}
		out := compact(map[string]any{"type": typ, "product_id": productID})
		if v, ok, err := positive("promotionPlanId"); err != nil {
			return nil, err
		} else if ok {
			out["promotion_plan_id"] = v
		}
		return out, nil
	case "invite_promoter":
		promoterID, hasPromoter := input["promoterId"].(string)
		finderID, hasFinder := input["finderId"].(string)
		if hasPromoter == hasFinder {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Supply exactly one of promoterId or finderId.")
		}
		if hasPromoter {
			return map[string]any{"promoter_id": promoterID}, nil
		}
		return map[string]any{"finder_id": finderID}, nil
	case "update_league_plan":
		typ, err := requiredPositive("type")
		if err != nil || (typ != 100 && typ != 300) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type must be 100 or 300.")
		}
		productID, err := requiredPositive("productId")
		if err != nil {
			return nil, err
		}
		planID, err := requiredPositive("promotionPlanId")
		if err != nil {
			return nil, err
		}
		operateType, err := requiredPositive("operateType")
		if err != nil || (operateType != 1 && operateType != 2 && operateType != 4) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "operateType must be 1, 2 or 4.")
		}
		if input["exclusiveInfo"] != nil || input["exclusive_info"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Audience and timing edits are not supported by this action.")
		}
		out := map[string]any{"type": typ, "product_id": productID, "promotion_plan_id": planID, "operate_type": operateType}
		if operateType == 1 {
			ratio, ok, err := providers.ProviderOptionalNumber(input, "ratio")
			if err != nil || !ok || ratio < 0 || ratio > 90 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ratio must be between 0 and 90 for operateType 1.")
			}
			out["ratio"] = ratio
		} else if input["ratio"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ratio must be omitted for operateType 2 or 4.")
		}
		return out, nil
	case "league_promoters":
		out := map[string]any{"page_index": 1, "page_size": pageSize(20, 20)}
		if v, ok, err := positive("pageIndex"); err != nil {
			return nil, err
		} else if ok {
			out["page_index"] = v
		}
		return out, nil
	case "get_league_promoter":
		appid, hasAppid := input["talentAppid"].(string)
		key, hasKey := input["talentSearchKey"].(string)
		if hasAppid == hasKey {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Supply exactly one of talentAppid or talentSearchKey.")
		}
		if hasAppid {
			return map[string]any{"talent_appid": appid}, nil
		}
		return map[string]any{"talent_search_key": key}, nil
	case "compass_product_data":
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		parsed, err := time.Parse("20060102", date)
		if err != nil || parsed.Format("20060102") != date {
			return nil, contract.Errorf(contract.ErrInvalidInput, "date must be a valid YYYYMMDD date.")
		}
		today := time.Now().In(time.FixedZone("CST", 8*3600)).Format("20060102")
		if date >= today {
			return nil, contract.Errorf(contract.ErrInvalidInput, "date must be yesterday or earlier in Asia/Shanghai.")
		}
		productID, err := requiredPositive("productId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"ds": date, "product_id": productID}, nil
	case "restricted_info":
		items, ok := input["productIds"].([]any)
		if !ok || len(items) < 1 || len(items) > 50 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "productIds must contain 1 to 50 product ids.")
		}
		ids := make([]any, 0, len(items))
		for _, item := range items {
			n, ok := providers.ProviderInteger(item)
			if !ok || n < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "productIds must contain only positive integers.")
			}
			ids = append(ids, n)
		}
		return map[string]any{"product_ids": ids}, nil
	case "upload_image":
		imageURL, err := providers.ProviderInputString(input, "imageUrl")
		if err != nil {
			return nil, err
		}
		return map[string]any{"img_url": imageURL}, nil
	case "cat_id":
		id, err := requiredPositive("catId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"cat_id": id}, nil
	case "audit_id":
		id, err := requiredPositive("auditId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"audit_id": id}, nil
	case "apply_category":
		info, ok := input["categoryInfo"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo must be an object.")
		}
		cats, err := requiredObjectArrayIn(info, "cats_v2")
		if err != nil {
			return nil, err
		}
		for _, cat := range cats {
			record, ok := cat.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.cats_v2 must contain objects.")
			}
			n, ok := providers.ProviderInteger(record["cat_id"])
			if !ok || n < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.cats_v2[].cat_id must be a positive integer.")
			}
			record["cat_id"] = n
		}
		groups, err := requiredObjectArrayIn(info, "license_group_list")
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			record, ok := group.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.license_group_list must contain objects.")
			}
			n, ok := providers.ProviderInteger(record["license_group_id"])
			if !ok || n < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.license_group_list[].license_group_id must be a positive integer.")
			}
			record["license_group_id"] = n
			license, ok := record["license"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.license_group_list[].license must be an object.")
			}
			licenseID, ok := providers.ProviderInteger(license["license_id"])
			if !ok || licenseID < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryInfo.license_group_list[].license.license_id must be a positive integer.")
			}
			license["license_id"] = licenseID
		}
		categoryInfo := make(map[string]any, len(info)+1)
		for k, v := range info {
			categoryInfo[k] = v
		}
		categoryInfo["is_new_apply_cat"] = true
		return map[string]any{"category_info": categoryInfo}, nil
	case "category_permissions":
		out := map[string]any{"is_filter_status": false}
		if status, ok, err := providers.ProviderOptionalInt(input, "status"); err != nil {
			return nil, err
		} else if ok {
			out["is_filter_status"] = true
			out["status"] = status
		}
		return out, nil
	case "precheck_category":
		out := map[string]any{}
		if v, ok, err := positive("catId"); err != nil {
			return nil, err
		} else if ok {
			out["cat_id"] = v
		}
		return out, nil
	case "category_rule":
		catID, err := requiredPositive("catId")
		if err != nil {
			return nil, err
		}
		out := compact(map[string]any{"cat_id": catID})
		if v, ok, err := providers.ProviderOptionalInt(input, "releaseMode"); err != nil {
			return nil, err
		} else if ok {
			out["release_mode"] = v
		}
		if v, ok, err := positive("brandId"); err != nil {
			return nil, err
		} else if ok {
			out["brand_id"] = v
		}
		return out, nil
	case "valid_brands":
		return compact(map[string]any{"page_size": pageSize(50, 10), "next_key": providers.ProviderOptionalString(input, "nextKey")}), nil
	case "product", "product_update":
		if n, ok, err := providers.ProviderOptionalInt(input, "deliverMethod"); err == nil && ok && n == 3 && input["deliverAcctType"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "deliverAcctType is required when deliverMethod is 3.")
		}
		out := weixinStoreMapKeys(input, weixinStoreProductFields)
		if route.Body == "product_update" {
			id, err := idString("productId")
			if err != nil {
				return nil, err
			}
			out["product_id"] = id
		}
		return out, nil
	case "get_product":
		id, err := idString("productId")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"product_id": id}
		if v, ok, err := bounded("dataType", 1, 3); err != nil {
			return nil, err
		} else if ok {
			out["data_type"] = v
		}
		return out, nil
	case "list_products":
		out := compact(map[string]any{
			"page_size": pageSize(30, 10),
			"next_key":  providers.ProviderOptionalString(input, "nextKey"),
		})
		if n, ok := providers.ProviderInteger(input["status"]); ok {
			out["status"] = n
		}
		return out, nil
	case "product_id":
		id, err := idString("productId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"product_id": id}, nil
	case "product_stock":
		id, err := idString("productId")
		if err != nil {
			return nil, err
		}
		skus, err := requiredObjectArray("skus")
		if err != nil {
			return nil, err
		}
		return map[string]any{"product_id": id, "skus": skus}, nil
	case "list_orders":
		create, update, err := timeRanges(7*24*60*60, "7 days")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"next_key": providers.ProviderOptionalString(input, "nextKey"), "page_size": pageSize(100, 0)}
		if create != nil {
			out["create_time_range"] = create
		}
		if update != nil {
			out["update_time_range"] = update
		}
		if out["page_size"] == 0 {
			delete(out, "page_size")
		}
		if n, ok := providers.ProviderInteger(input["status"]); ok {
			out["status"] = n
		}
		if v := providers.ProviderOptionalString(input, "openid"); v != "" {
			out["openid"] = v
		}
		return out, nil
	case "order_id":
		id, err := idString("orderId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"order_id": id}, nil
	case "merchant_notes":
		id, err := idString("orderId")
		if err != nil {
			return nil, err
		}
		notes, err := providers.ProviderInputString(input, "merchantNotes")
		if err != nil {
			return nil, err
		}
		out := compact(map[string]any{"order_id": id, "merchant_notes": notes})
		if v, ok, err := bounded("tagColor", 0, 4); err != nil {
			return nil, err
		} else if ok {
			out["merchant_notes_tag_color"] = v
		}
		return out, nil
	case "send_delivery":
		id, err := idString("orderId")
		if err != nil {
			return nil, err
		}
		deliveries, err := requiredObjectArray("deliveries")
		if err != nil {
			return nil, err
		}
		mapped := make([]any, 0, len(deliveries))
		for _, delivery := range deliveries {
			record, ok := delivery.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "deliveries must contain objects.")
			}
			deliverType, ok, err := providers.ProviderOptionalInt(record, "deliverType")
			if err != nil || (deliverType != 1 && deliverType != 3) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "deliveries[].deliverType must be 1 (express) or 3 (virtual goods).")
			}
			if deliverType == 1 && (record["waybillId"] == nil || record["deliveryId"] == nil) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "deliveries[].waybillId and deliveries[].deliveryId are required when deliverType is 1.")
			}
			entry := weixinStoreMapKeys(record, weixinStoreDeliveryFields)
			delete(entry, "productInfos")
			products, err := requiredObjectArrayIn(record, "productInfos")
			if err != nil {
				return nil, err
			}
			mappedProducts := make([]any, 0, len(products))
			for _, product := range products {
				productRecord, ok := product.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "deliveries[].productInfos must contain objects.")
				}
				mappedProducts = append(mappedProducts, weixinStoreMapKeys(productRecord, weixinStoreDeliveryProductFields))
			}
			entry["product_infos"] = mappedProducts
			mapped = append(mapped, entry)
		}
		return map[string]any{"order_id": id, "delivery_list": mapped}, nil
	case "delivery_companies":
		ewaybill := false
		if b, ok := input["ewaybillOnly"].(bool); ok {
			ewaybill = b
		}
		return map[string]any{"ewaybill_only": ewaybill}, nil
	case "offset_limit":
		out := offsetLimit()
		if out == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative and limit must be positive.")
		}
		return out, nil
	case "template_id":
		id, err := providers.ProviderInputString(input, "templateId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"template_id": id}, nil
	case "address_id":
		id, err := providers.ProviderInputString(input, "addressId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"address_id": id}, nil
	case "list_aftersales":
		create, update, err := timeRanges(24*60*60, "24 hours")
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		if create != nil {
			out["begin_create_time"] = create["start_time"]
			out["end_create_time"] = create["end_time"]
		}
		if update != nil {
			out["begin_update_time"] = update["start_time"]
			out["end_update_time"] = update["end_time"]
		}
		if next := providers.ProviderOptionalString(input, "nextKey"); next != "" {
			out["next_key"] = next
		}
		return out, nil
	case "aftersale_order_id":
		id, err := providers.ProviderInputString(input, "afterSaleOrderId")
		if err != nil {
			return nil, err
		}
		return map[string]any{"after_sale_order_id": id}, nil
	case "accept_aftersale":
		id, err := providers.ProviderInputString(input, "afterSaleOrderId")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"after_sale_order_id": id}
		if address := providers.ProviderOptionalString(input, "addressId"); address != "" {
			out["address_id"] = address
		}
		if v, ok, err := bounded("acceptType", 1, 2); err != nil {
			return nil, err
		} else if ok {
			out["accept_type"] = v
		}
		return out, nil
	case "reject_aftersale":
		id, err := providers.ProviderInputString(input, "afterSaleOrderId")
		if err != nil {
			return nil, err
		}
		reasonType, err := requiredPositive("rejectReasonType")
		if err != nil {
			return nil, err
		}
		return compact(map[string]any{
			"after_sale_order_id": id, "reject_reason_type": reasonType,
			"reject_reason": providers.ProviderOptionalString(input, "rejectReason"),
		}), nil
	}
	return map[string]any{}, nil
}

func requiredObjectArrayIn(record map[string]any, name string) ([]any, error) {
	items, ok := record[name].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", name)
	}
	return items, nil
}
