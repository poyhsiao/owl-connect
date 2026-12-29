package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const keepaBaseURL = "https://api.keepa.com"

var keepaMarketplaces = map[string]int{
	"US": 1, "GB": 2, "DE": 3, "FR": 4, "JP": 5, "CA": 6,
	"IT": 8, "ES": 9, "IN": 10, "MX": 11, "BR": 12,
}

var keepaPriceTypeIndexes = map[string]int{
	"AMAZON": 0, "NEW": 1, "USED": 2, "SALES": 3, "LISTPRICE": 4, "COLLECTIBLE": 5,
	"REFURBISHED": 6, "NEW_FBM_SHIPPING": 7, "LIGHTNING_DEAL": 8, "WAREHOUSE": 9,
	"NEW_FBA": 10, "COUNT_NEW": 11, "COUNT_USED": 12, "COUNT_REFURBISHED": 13,
	"COUNT_COLLECTIBLE": 14, "EXTRA_INFO_UPDATES": 15, "RATING": 16, "COUNT_REVIEWS": 17,
	"BUY_BOX_SHIPPING": 18, "USED_NEW_SHIPPING": 19, "USED_VERY_GOOD_SHIPPING": 20,
	"USED_GOOD_SHIPPING": 21, "USED_ACCEPTABLE_SHIPPING": 22,
	"COLLECTIBLE_NEW_SHIPPING": 23, "COLLECTIBLE_VERY_GOOD_SHIPPING": 24,
	"COLLECTIBLE_GOOD_SHIPPING": 25, "COLLECTIBLE_ACCEPTABLE_SHIPPING": 26,
	"REFURBISHED_SHIPPING": 27, "EBAY_NEW_SHIPPING": 28, "EBAY_USED_SHIPPING": 29,
	"TRADE_IN": 30, "RENT": 31, "BUY_BOX_USED_SHIPPING": 32, "PRIME_EXCL": 33,
	"COUNT_NEW_FBA": 34, "COUNT_NEW_FBM": 35,
}

var keepaDealSortTypes = map[string]int{
	"newest": 1, "absolute_delta": 2, "sales_rank": 3, "percentage_delta": 4,
}

// keepaExecutor implements the Keepa product, deal, category and seller actions.
type keepaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKeepaExecutor() *keepaExecutor {
	return &keepaExecutor{client: http.DefaultClient, baseURL: keepaBaseURL}
}

func (e *keepaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Keepa", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var path string
	var body any
	var normalize func(map[string]any) (any, error)

	switch req.ActionID {
	case "keepa.get_token_status":
		path = "/token"
		normalize = func(payload map[string]any) (any, error) {
			return map[string]any{"meta": keepaMeta(payload)}, nil
		}
	case "keepa.get_product_snapshot", "keepa.get_product_history":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/product"
		isHistory := req.ActionID == "keepa.get_product_history"
		if err := keepaProductQuery(req.Input, query, domain, isHistory); err != nil {
			return nil, err
		}
		if isHistory {
			if days, ok, err := providers.ProviderOptionalInt(req.Input, "days"); err != nil {
				return nil, err
			} else if ok {
				if days < 1 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "days must be at least 1.")
				}
				query.Set("days", strconv.Itoa(days))
			}
		}
		marketplace := providers.ProviderStringOrEmpty(req.Input["marketplace"])
		normalize = func(payload map[string]any) (any, error) {
			products, err := keepaObjectArray(payload, "products")
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"marketplace":              marketplace,
				"priceValuesUseMinorUnits": true,
				"products":                 products,
				"meta":                     keepaMeta(payload),
			}, nil
		}
	case "keepa.find_products":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		filters, ok := req.Input["filters"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an object.")
		}
		path = "/query"
		query.Set("domain", strconv.Itoa(domain))
		raw, err := json.Marshal(filters)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
		}
		query.Set("selection", string(raw))
		normalize = func(payload map[string]any) (any, error) {
			return map[string]any{
				"marketplace":  providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"asins":        keepaStringArray(payload["asinList"]),
				"totalResults": providers.ProviderNullableNumber(payload["totalResults"]),
				"meta":         keepaMeta(payload),
			}, nil
		}
	case "keepa.search_categories", "keepa.lookup_categories":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		query.Set("domain", strconv.Itoa(domain))
		if req.ActionID == "keepa.search_categories" {
			term, err := providers.ProviderInputString(req.Input, "term")
			if err != nil {
				return nil, err
			}
			path = "/search"
			query.Set("type", "category")
			query.Set("term", term)
			keepaIncludeParents(req.Input, query)
		} else {
			ids, ok := req.Input["categoryIds"].([]any)
			if !ok || len(ids) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "categoryIds must be a non-empty array of integers.")
			}
			values := make([]string, 0, len(ids))
			for _, item := range ids {
				value, ok, err := providers.ProviderOptionalInt(map[string]any{"v": item}, "v")
				if err != nil || !ok || value < 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "categoryIds must contain non-negative integers.")
				}
				values = append(values, strconv.Itoa(value))
			}
			if len(values) > 1 && values[0] == "0" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "root category lookup must use categoryIds [0] alone.")
			}
			path = "/category"
			query.Set("category", strings.Join(values, ","))
			if parents, ok, err := keepaBoolParam(req.Input, "includeParents"); err != nil {
				return nil, err
			} else if ok && parents {
				query.Set("parents", "1")
			} else {
				query.Set("parents", "0")
			}
		}
		normalize = func(payload map[string]any) (any, error) {
			return map[string]any{
				"marketplace":     providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"categories":      keepaObjectMap(payload["categories"]),
				"categoryParents": keepaObjectMap(payload["categoryParents"]),
				"meta":            keepaMeta(payload),
			}, nil
		}
	case "keepa.get_best_sellers":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		category, ok := req.Input["category"]
		if !ok || category == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "category is required.")
		}
		switch category.(type) {
		case string, float64:
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "category must be a string or integer.")
		}
		path = "/bestsellers"
		query.Set("domain", strconv.Itoa(domain))
		query.Set("category", providers.ProviderStringValue(category))
		normalize = func(payload map[string]any) (any, error) {
			list, _ := payload["bestSellersList"].(map[string]any)
			if list == nil {
				list = map[string]any{}
			}
			return map[string]any{
				"marketplace": providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"categoryId":  providers.ProviderNullableNumber(list["categoryId"]),
				"lastUpdate":  providers.ProviderNullableNumber(list["lastUpdate"]),
				"asins":       keepaStringArray(list["asinList"]),
				"raw":         list,
				"meta":        keepaMeta(payload),
			}, nil
		}
	case "keepa.find_deals":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		priceType, err := providers.ProviderInputString(req.Input, "priceType")
		if err != nil {
			return nil, err
		}
		metricIndex, ok := keepaPriceTypeIndexes[priceType]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "unsupported deal price type: %s.", priceType)
		}
		path = "/deal"
		body, err = keepaDealBody(req.Input, domain, metricIndex)
		if err != nil {
			return nil, err
		}
		normalize = func(payload map[string]any) (any, error) {
			deals, _ := payload["deals"].(map[string]any)
			if deals == nil {
				deals = map[string]any{}
			}
			dealItems, err := keepaObjectArray(deals, "dr")
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"marketplace":   providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"deals":         dealItems,
				"categoryIds":   keepaNumberArray(deals["categoryIds"]),
				"categoryNames": keepaStringArray(deals["categoryNames"]),
				"categoryCount": keepaNumberArray(deals["categoryCount"]),
				"raw":           deals,
				"meta":          keepaMeta(payload),
			}, nil
		}
	case "keepa.get_seller_snapshot":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		ids, ok := req.Input["sellerIds"].([]any)
		if !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sellerIds must be a non-empty array.")
		}
		values := make([]string, 0, len(ids))
		for _, item := range ids {
			text, ok := item.(string)
			if !ok || text == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sellerIds must contain non-empty strings.")
			}
			values = append(values, text)
		}
		path = "/seller"
		query.Set("domain", strconv.Itoa(domain))
		query.Set("seller", strings.Join(values, ","))
		normalize = func(payload map[string]any) (any, error) {
			sellers := keepaObjectMap(payload["sellers"])
			items := make([]any, 0, len(sellers))
			for sellerID, value := range sellers {
				record, _ := value.(map[string]any)
				if record == nil {
					record = map[string]any{}
				}
				out := keepaCopy(record)
				out["sellerId"] = sellerID
				out["sellerName"] = providers.ProviderNullableString(record["sellerName"])
				out["raw"] = record
				items = append(items, out)
			}
			return map[string]any{
				"marketplace": providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"sellers":     items,
				"meta":        keepaMeta(payload),
			}, nil
		}
	case "keepa.search_products":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		term, err := providers.ProviderInputString(req.Input, "term")
		if err != nil {
			return nil, err
		}
		path = "/search"
		query.Set("domain", strconv.Itoa(domain))
		query.Set("type", "product")
		query.Set("term", term)
		if asinsOnly, ok, err := keepaBoolParam(req.Input, "asinsOnly"); err != nil {
			return nil, err
		} else if ok && asinsOnly {
			query.Set("asins-only", "1")
		}
		if err := keepaStatsQuery(req.Input, query); err != nil {
			return nil, err
		}
		if hours, ok, err := providers.ProviderOptionalInt(req.Input, "updateHours"); err != nil {
			return nil, err
		} else if ok {
			if hours < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "updateHours must be non-negative.")
			}
			query.Set("update", strconv.Itoa(hours))
		}
		if history, ok, err := keepaBoolParam(req.Input, "includeHistory"); err != nil {
			return nil, err
		} else if ok && !history {
			query.Set("history", "0")
		}
		if rating, ok, err := keepaBoolParam(req.Input, "includeRating"); err != nil {
			return nil, err
		} else if ok && rating {
			query.Set("rating", "1")
		}
		normalize = func(payload map[string]any) (any, error) {
			products, err := keepaObjectArray(payload, "products")
			if err != nil {
				return nil, err
			}
			asins := keepaStringArray(payload["asinList"])
			if len(asins) == 0 {
				for _, item := range products {
					if record, ok := item.(map[string]any); ok {
						if asin, _ := record["asin"].(string); asin != "" {
							asins = append(asins, asin)
						}
					}
				}
			}
			return map[string]any{
				"marketplace": providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"asins":       asins,
				"products":    products,
				"meta":        keepaMeta(payload),
			}, nil
		}
	case "keepa.find_sellers":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		filters, ok := req.Input["filters"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an object.")
		}
		hasBusinessFilter := false
		for key := range filters {
			switch key {
			case "page", "perPage", "sort", "minMatch":
			default:
				hasBusinessFilter = true
			}
		}
		if !hasBusinessFilter {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Seller Finder requires at least one business filter.")
		}
		body = filters
		path = "/sellerquery"
		query.Set("domain", strconv.Itoa(domain))
		normalize = func(payload map[string]any) (any, error) {
			return map[string]any{
				"marketplace":  providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"sellerIds":    keepaStringArray(payload["sellerIdList"]),
				"totalResults": providers.ProviderNullableNumber(payload["totalResults"]),
				"meta":         keepaMeta(payload),
			}, nil
		}
	case "keepa.get_most_rated_sellers":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/topseller"
		query.Set("domain", strconv.Itoa(domain))
		normalize = func(payload map[string]any) (any, error) {
			window, info := keepaWindow(keepaStringArray(payload["sellerIdList"]), req.Input)
			out := map[string]any{
				"marketplace": providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"sellerIds":   window,
				"meta":        keepaMeta(payload),
			}
			for k, v := range info {
				out[k] = v
			}
			return out, nil
		}
	case "keepa.get_seller_storefront":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		sellerID, err := providers.ProviderInputString(req.Input, "sellerId")
		if err != nil {
			return nil, err
		}
		path = "/seller"
		query.Set("domain", strconv.Itoa(domain))
		query.Set("seller", sellerID)
		query.Set("storefront", "1")
		normalize = func(payload map[string]any) (any, error) {
			sellers := keepaObjectMap(payload["sellers"])
			rawSeller, _ := sellers[sellerID].(map[string]any)
			asins := keepaStringArray(rawSeller["asinList"])
			lastSeen, _ := rawSeller["asinListLastSeen"].([]any)
			items := make([]any, 0, len(asins))
			for index, asin := range asins {
				items = append(items, map[string]any{"asin": providers.ProviderStringValue(asin), "lastSeen": keepaScalar(lastSeenAt(lastSeen, index))})
			}
			window, info := keepaWindow(items, req.Input)
			var seller any
			if rawSeller != nil {
				record := keepaCopy(rawSeller)
				delete(record, "asinList")
				delete(record, "asinListLastSeen")
				record["sellerId"] = sellerID
				record["raw"] = rawSeller
				seller = record
			}
			out := map[string]any{
				"marketplace": providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"seller":      seller,
				"items":       window,
				"meta":        keepaMeta(payload),
			}
			for k, v := range info {
				out[k] = v
			}
			return out, nil
		}
	case "keepa.get_lightning_deal", "keepa.list_lightning_deals":
		domain, err := keepaMarketplaceID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/lightningdeal"
		query.Set("domain", strconv.Itoa(domain))
		if req.ActionID == "keepa.get_lightning_deal" {
			asin, err := providers.ProviderInputString(req.Input, "asin")
			if err != nil {
				return nil, err
			}
			query.Set("asin", asin)
		}
		if state := providers.ProviderOptionalString(req.Input, "state"); state != "" {
			switch state {
			case "AVAILABLE", "WAITLIST", "SOLDOUT", "WAITLISTFULL", "EXPIRED", "SUPPRESSED":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "state is invalid.")
			}
			query.Set("state", state)
		}
		normalize = func(payload map[string]any) (any, error) {
			deals, err := keepaObjectArray(payload, "lightningDeals")
			if err != nil {
				return nil, err
			}
			if req.ActionID == "keepa.list_lightning_deals" {
				window, info := keepaWindow(deals, req.Input)
				out := map[string]any{
					"marketplace":    providers.ProviderStringOrEmpty(req.Input["marketplace"]),
					"lightningDeals": window,
					"meta":           keepaMeta(payload),
				}
				for k, v := range info {
					out[k] = v
				}
				return out, nil
			}
			return map[string]any{
				"marketplace":    providers.ProviderStringOrEmpty(req.Input["marketplace"]),
				"lightningDeals": deals,
				"meta":           keepaMeta(payload),
			}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	headers := map[string]string{"Accept": "application/json"}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
		headers["Content-Type"] = "application/json;charset=UTF-8"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keepa returned an invalid response envelope.")
	}
	if status < 200 || status >= 300 || object["error"] != nil {
		return nil, keepaStatusError(raw, status, secret)
	}

	return normalize(object)
}

func keepaMarketplaceID(input map[string]any) (int, error) {
	marketplace, err := providers.ProviderInputString(input, "marketplace")
	if err != nil {
		return 0, err
	}
	domain, ok := keepaMarketplaces[marketplace]
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "unsupported marketplace: %s.", marketplace)
	}

	return domain, nil
}

func keepaProductQuery(input map[string]any, query url.Values, domain int, history bool) error {
	asins := keepaStringArray(input["asins"])
	codes := keepaStringArray(input["codes"])
	asinTexts := keepaJoinStrings(input["asins"], ",")
	codeTexts := keepaJoinStrings(input["codes"], ",")
	if (len(asins) == 0) == (len(codes) == 0) {
		return contract.Errorf(contract.ErrInvalidInput, "provide either asins or codes.")
	}
	itemCount := len(asins)
	if itemCount == 0 {
		itemCount = len(codes)
	}
	offers, hasOffers, err := providers.ProviderOptionalInt(input, "offers")
	if err != nil {
		return err
	}
	if hasOffers {
		if offers < 20 || offers > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "offers must be between 20 and 100.")
		}
		if itemCount > 20 {
			return contract.Errorf(contract.ErrInvalidInput, "offers can only be requested for up to 20 ASINs or product codes.")
		}
	}
	if _, ok, err := providers.ProviderOptionalInt(input, "codeLimit"); err != nil {
		return err
	} else if ok && len(codes) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "codeLimit requires codes.")
	}
	if live, ok, err := keepaBoolParam(input, "onlyLiveOffers"); err != nil {
		return err
	} else if ok && live && !hasOffers {
		return contract.Errorf(contract.ErrInvalidInput, "onlyLiveOffers requires offers.")
	}
	if stock, ok, err := keepaBoolParam(input, "includeStock"); err != nil {
		return err
	} else if ok && stock && !hasOffers {
		return contract.Errorf(contract.ErrInvalidInput, "includeStock requires offers.")
	}

	if len(asins) > 0 {
		query.Set("asin", asinTexts)
	} else {
		query.Set("code", codeTexts)
	}
	query.Set("domain", strconv.Itoa(domain))
	if history {
		query.Set("history", "1")
	} else {
		query.Set("history", "0")
	}
	if err := keepaStatsQuery(input, query); err != nil {
		return err
	}
	for inputKey, outputKey := range map[string]string{
		"codeLimit": "code-limit", "updateHours": "update", "offers": "offers",
	} {
		if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err != nil {
			return err
		} else if ok {
			query.Set(outputKey, strconv.Itoa(value))
		}
	}
	for inputKey, outputKey := range map[string]string{
		"onlyLiveOffers": "only-live-offers", "includeBuyBox": "buybox", "includeRating": "rating",
		"includeVideos": "videos", "includeAPlus": "aplus", "includeStock": "stock",
		"includeHistoricalVariations": "historical-variations",
	} {
		if flag, ok, err := keepaBoolParam(input, inputKey); err != nil {
			return err
		} else if ok && flag {
			query.Set(outputKey, "1")
		}
	}

	return nil
}

func keepaStatsQuery(input map[string]any, query url.Values) error {
	days, hasDays, err := providers.ProviderOptionalInt(input, "statsDays")
	if err != nil {
		return err
	}
	statsRange, hasRange := input["statsRange"].(map[string]any)
	if hasDays && hasRange {
		return contract.Errorf(contract.ErrInvalidInput, "statsDays and statsRange are mutually exclusive.")
	}
	if hasRange {
		startRaw, endRaw := statsRange["start"], statsRange["end"]
		if (startRaw == nil) != (endRaw == nil) {
			return contract.Errorf(contract.ErrInvalidInput, "statsRange requires matching start and end.")
		}
		start, startOK := keepaRangeValue(startRaw)
		end, endOK := keepaRangeValue(endRaw)
		if !startOK || !endOK || start >= end {
			return contract.Errorf(contract.ErrInvalidInput, "statsRange requires matching types and start before end.")
		}
		query.Set("stats", providers.ProviderStringValue(startRaw)+","+providers.ProviderStringValue(endRaw))
	} else if hasDays {
		if days < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "statsDays must be at least 1.")
		}
		query.Set("stats", strconv.Itoa(days))
	}

	return nil
}

func keepaRangeValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case string:
		parsed, err := time.Parse(time.RFC3339, typed)
		if err == nil {
			return float64(parsed.UnixMilli()), true
		}
		return 0, false
	default:
		return 0, false
	}
}

func keepaDealBody(input map[string]any, domain, metricIndex int) (map[string]any, error) {
	sortBy := "newest"
	if text := providers.ProviderOptionalString(input, "sortBy"); text != "" {
		if _, ok := keepaDealSortTypes[text]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortBy is invalid.")
		}
		sortBy = text
	}
	invert, ok, err := keepaBoolParam(input, "invertSort")
	if err != nil {
		return nil, err
	}
	if ok && invert && sortBy == "newest" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "newest deal sorting cannot be inverted.")
	}
	sortType := keepaDealSortTypes[sortBy]
	if ok && invert {
		sortType = -sortType
	}
	body := map[string]any{
		"domainId":   domain,
		"priceTypes": []any{metricIndex},
		"sortType":   sortType,
		"dateRange":  0,
		"page":       0,
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		if page < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be non-negative.")
		}
		body["page"] = page
	}
	if dateRange, ok, err := providers.ProviderOptionalInt(input, "dateRange"); err != nil {
		return nil, err
	} else if ok {
		if dateRange < 0 || dateRange > 3 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "dateRange must be between 0 and 3.")
		}
		body["dateRange"] = dateRange
	}
	for inputKey, outputKey := range map[string]string{
		"isLowestEver": "isLowest", "isLowest90Days": "isLowest90", "isLowestOffer": "isLowestOffer",
		"isHighest": "isHighest", "isBackInStock": "isBackInStock", "isOutOfStock": "isOutOfStock",
		"hasReviews": "hasReviews", "isPrimeExclusive": "isPrimeExclusive",
		"mustHaveAmazonOffer": "mustHaveAmazonOffer", "mustNotHaveAmazonOffer": "mustNotHaveAmazonOffer",
		"singleVariation": "singleVariation", "isRisers": "isRisers",
	} {
		if flag, ok, err := keepaBoolParam(input, inputKey); err != nil {
			return nil, err
		} else if ok {
			body[outputKey] = flag
		}
	}
	for inputKey, outputKey := range map[string]string{
		"includeCategories": "includeCategories", "excludeCategories": "excludeCategories",
		"warehouseConditions": "warehouseConditions", "currentRange": "currentRange",
		"deltaRange": "deltaRange", "deltaPercentRange": "deltaPercentRange",
		"salesRankRange": "salesRankRange", "deltaLastRange": "deltaLastRange",
	} {
		if values := keepaNumberArray(input[inputKey]); len(values) > 0 {
			body[outputKey] = values
		}
	}
	if title := providers.ProviderOptionalString(input, "titleSearch"); title != "" {
		body["titleSearch"] = title
	}
	if rating, ok, err := providers.ProviderOptionalInt(input, "minimumRating"); err != nil {
		return nil, err
	} else if ok {
		if rating < 0 || rating > 50 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "minimumRating must be between 0 and 50.")
		}
		body["minimumRating"] = rating
	}

	return body, nil
}

func keepaBoolParam(input map[string]any, name string) (bool, bool, error) {
	switch typed := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return typed, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func keepaIncludeParents(input map[string]any, query url.Values) {
	if parents, ok, err := keepaBoolParam(input, "includeParents"); err == nil && ok && parents {
		query.Set("parents", "1")
	}
}

func keepaScalar(value any) any {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return value
	}
}

func keepaStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			result = append(result, text)
		}
	}

	return result
}

func keepaJoinStrings(value any, separator string) string {
	items := keepaStringArray(value)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderStringValue(item))
	}

	return strings.Join(parts, separator)
}

func keepaNumberArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(float64); ok {
			result = append(result, item)
		}
	}

	return result
}

func keepaObjectArray(object map[string]any, key string) ([]any, error) {
	items, ok := object[key].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keepa response is missing "+key+".")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Keepa "+key+" item must be an object.")
		}
	}

	return items, nil
}

func keepaObjectMap(value any) map[string]any {
	object, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return object
}

func keepaCopy(record map[string]any) map[string]any {
	out := make(map[string]any, len(record))
	for k, v := range record {
		out[k] = v
	}

	return out
}

func keepaMeta(payload map[string]any) map[string]any {
	return map[string]any{
		"tokensLeft":         providers.ProviderNullableNumber(payload["tokensLeft"]),
		"refillIn":           providers.ProviderNullableNumber(payload["refillIn"]),
		"refillRate":         providers.ProviderNullableNumber(payload["refillRate"]),
		"timestamp":          providers.ProviderNullableNumber(payload["timestamp"]),
		"tokenFlowReduction": providers.ProviderNullableNumber(payload["tokenFlowReduction"]),
	}
}

func keepaWindow(items []any, input map[string]any) ([]any, map[string]any) {
	offset := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok && value > 0 {
		offset = value
	}
	limit := len(items)
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok && value > 0 && value < limit {
		limit = value
	}
	if offset > len(items) {
		offset = len(items)
	}
	end := offset + limit
	if end > len(items) {
		end = len(items)
	}
	return items[offset:end], map[string]any{"offset": offset, "limit": limit, "total": len(items)}
}

func lastSeenAt(items []any, index int) any {
	if index < len(items) {
		return items[index]
	}

	return nil
}

func keepaStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			if errObject, ok := object["error"].(map[string]any); ok {
				for _, field := range []string{"message", "details", "type"} {
					if text, _ := errObject[field].(string); text != "" {
						message = text
						break
					}
				}
			}
		}
	}
	if message == "" {
		message = "Keepa request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
