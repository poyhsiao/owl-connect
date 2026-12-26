package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const tianapiBaseURL = "https://apis.tianapi.com"

var tianapiPaths = map[string]string{
	"tianapi.list_zodiac_compatibilities":     "/zodiac/index",
	"tianapi.get_account_usage":               "/userinfo/index",
	"tianapi.list_network_trending":           "/networkhot/index",
	"tianapi.list_netease_trending":           "/networkhot/wangyi",
	"tianapi.list_phoenix_trending":           "/networkhot/fenghuang",
	"tianapi.list_baidu_trending":             "/nethot/index",
	"tianapi.list_weibo_trending":             "/weibohot/index",
	"tianapi.list_douyin_trending":            "/douyinhot/index",
	"tianapi.list_toutiao_trending":           "/toutiaohot/index",
	"tianapi.list_tencent_trending":           "/wxhottopic/index",
	"tianapi.get_daily_horoscope":             "/star/index",
	"tianapi.get_constellation_compatibility": "/xingzuo/index",
	"tianapi.get_almanac":                     "/lunar/index",
	"tianapi.get_full_almanac":                "/lunar/calendar",
	"tianapi.get_zodiac_compatibility":        "/zodiac/index",
	"tianapi.get_blood_type_compatibility":    "/blood/index",
	"tianapi.get_birthday_personality":        "/dob/index",
	"tianapi.search_dream_interpretations":    "/dream/index",
	"tianapi.get_number_fortune":              "/jixiong/index",
	"tianapi.get_solar_term":                  "/jieqi/index",
	"tianapi.query_holidays":                  "/jiejiari/index",
}

var tianapiSigns = map[string][2]string{
	"aries": {"aries", "白羊"}, "taurus": {"taurus", "金牛"}, "gemini": {"gemini", "双子"},
	"cancer": {"cancer", "巨蟹"}, "leo": {"leo", "狮子"}, "virgo": {"virgo", "处女"},
	"libra": {"libra", "天秤"}, "scorpio": {"scorpio", "天蝎"}, "sagittarius": {"sagittarius", "射手"},
	"capricorn": {"capricorn", "摩羯"}, "aquarius": {"aquarius", "水瓶"}, "pisces": {"pisces", "双鱼"},
}

var tianapiZodiacAnimals = []string{"鼠", "牛", "虎", "兔", "龙", "蛇", "马", "羊", "猴", "鸡", "狗", "猪"}

type tianapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTianapiExecutor() *tianapiExecutor {
	return &tianapiExecutor{client: http.DefaultClient, baseURL: tianapiBaseURL}
}

func (e *tianapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := tianapiPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TianAPI", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if req.ActionID == "tianapi.list_zodiac_compatibilities" {
		return e.listZodiacCompatibilities(ctx, input, auth, secret)
	}
	query, err := tianapiQuery(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	result, err := e.request(ctx, path, query, auth, secret)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "tianapi.get_daily_horoscope" ||
		req.ActionID == "tianapi.search_dream_interpretations" ||
		req.ActionID == "tianapi.query_holidays" ||
		strings.HasPrefix(req.ActionID, "tianapi.list_") {
		if record, ok := result.(map[string]any); ok {
			if items, ok := record["list"].([]any); !ok {
				if record["list"] == nil {
					record["list"] = []any{}
				} else {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TianAPI result.list must be an array.")
				}
			} else {
				_ = items
			}
		}
	}

	return result, nil
}

func (e *tianapiExecutor) request(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	target := providers.ProviderURL(e.baseURL, path, query)
	payload, err := providers.APIKeyCall(ctx, e.client, "TianAPI", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TianAPI response must be an object.")
	}
	code, _ := providers.ProviderInteger(record["code"])
	if code != 200 {
		message := strings.TrimSpace(providers.ProviderOptionalString(record, "msg"))
		if message == "" {
			message = "TianAPI request failed"
		}
		if code == 240 || code == 260 || code == 270 || code == 280 || code == 290 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "TianAPI %d: %s", code, providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(tianapiStatusError(code, "TianAPI "+strconv.Itoa(code)+": "+message), secret)
	}
	result, ok := record["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TianAPI response is missing the result object.")
	}

	return result, nil
}

func tianapiStatusError(code int, message string) error {
	switch code {
	case 130:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case 190, 230:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func (e *tianapiExecutor) listZodiacCompatibilities(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	animal, err := providers.ProviderInputString(input, "animal")
	if err != nil {
		return nil, err
	}
	includeSelf, _, err := providers.ProviderOptionalBool(input, "includeSelf")
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(tianapiZodiacAnimals))
	for _, other := range tianapiZodiacAnimals {
		if !includeSelf && other == animal {
			continue
		}
		query := url.Values{}
		query.Set("me", animal)
		query.Set("he", other)
		result, err := e.request(ctx, "/zodiac/index", query, auth, secret)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"animal": animal, "otherAnimal": other, "result": result})
	}

	return map[string]any{"list": items}, nil
}

func tianapiQuery(action string, input map[string]any) (url.Values, error) {
	query := url.Values{}
	switch action {
	case "tianapi.get_account_usage":
		value, err := providers.ProviderInputString(input, "apiId")
		if err != nil {
			return nil, err
		}
		query.Set("apiid", value)
	case "tianapi.get_daily_horoscope":
		sign, err := providers.ProviderInputString(input, "sign")
		if err != nil {
			return nil, err
		}
		english, _, ok := tianapiNormalizeSign(sign)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sign must be one of the twelve zodiac constellations.")
		}
		query.Set("astro", english)
		if date := strings.TrimSpace(providers.ProviderOptionalString(input, "date")); date != "" {
			query.Set("date", date)
		}
	case "tianapi.get_constellation_compatibility":
		sign, err := providers.ProviderInputString(input, "sign")
		if err != nil {
			return nil, err
		}
		_, chinese, ok := tianapiNormalizeSign(sign)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sign must be one of the twelve zodiac constellations.")
		}
		query.Set("me", chinese)
		compareWithAll, _, err := providers.ProviderOptionalBool(input, "compareWithAll")
		if err != nil {
			return nil, err
		}
		if compareWithAll && input["otherSign"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "otherSign and compareWithAll cannot be used together.")
		}
		if input["otherSign"] != nil {
			other, err := providers.ProviderInputString(input, "otherSign")
			if err != nil {
				return nil, err
			}
			_, otherChinese, ok := tianapiNormalizeSign(other)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "otherSign must be one of the twelve zodiac constellations.")
			}
			query.Set("he", otherChinese)
		}
		if compareWithAll {
			query.Set("all", "1")
		}
	case "tianapi.get_almanac":
		date := strings.TrimSpace(providers.ProviderOptionalString(input, "date"))
		calendar := strings.TrimSpace(providers.ProviderOptionalString(input, "calendar"))
		if calendar == "lunar" {
			if date == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "date is required for lunar queries.")
			}
			parts := strings.Split(date, "-")
			if len(parts) != 3 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "lunar date must be YYYY-M-D within years 1970-2038.")
			}
			for _, part := range parts {
				value, err := strconv.Atoi(part)
				if err != nil || strconv.Itoa(value) != part {
					return nil, contract.Errorf(contract.ErrInvalidInput, "lunar date must be YYYY-M-D within years 1970-2038.")
				}
			}
			year, _ := strconv.Atoi(parts[0])
			month, _ := strconv.Atoi(parts[1])
			day, _ := strconv.Atoi(parts[2])
			if year < 1970 || year > 2038 || month < 1 || month > 12 || day < 1 || day > 30 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "lunar date must be YYYY-M-D within years 1970-2038.")
			}
			query.Set("date", strings.Join(parts, "-"))
			query.Set("type", "1")
		} else {
			if date != "" {
				if err := tianapiCheckDateYear(date, 1970, 2038); err != nil {
					return nil, err
				}
				query.Set("date", date)
			}
			query.Set("type", "0")
		}
	case "tianapi.get_full_almanac":
		if date := strings.TrimSpace(providers.ProviderOptionalString(input, "date")); date != "" {
			if err := tianapiCheckDateYear(date, 1900, 2100); err != nil {
				return nil, err
			}
			query.Set("date", date)
		}
	case "tianapi.get_zodiac_compatibility":
		for _, field := range []struct{ input, query string }{{"animal", "me"}, {"otherAnimal", "he"}} {
			value, err := providers.ProviderInputString(input, field.input)
			if err != nil {
				return nil, err
			}
			query.Set(field.query, value)
		}
	case "tianapi.get_blood_type_compatibility":
		for _, field := range []struct{ input, query string }{{"bloodType", "me"}, {"otherBloodType", "he"}} {
			value, err := providers.ProviderInputString(input, field.input)
			if err != nil {
				return nil, err
			}
			query.Set(field.query, value)
		}
	case "tianapi.get_birthday_personality":
		month, err := providers.ProviderPositiveInt(input, "month")
		if err != nil {
			return nil, err
		}
		if month > 12 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "month must be between 1 and 12.")
		}
		day, err := providers.ProviderPositiveInt(input, "day")
		if err != nil {
			return nil, err
		}
		maxDay := time.Date(2000, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC).Day()
		if day > maxDay {
			return nil, contract.Errorf(contract.ErrInvalidInput, "day is not valid for the birthday month.")
		}
		query.Set("m", strconv.Itoa(month))
		query.Set("d", strconv.Itoa(day))
	case "tianapi.search_dream_interpretations":
		keyword, err := providers.ProviderInputString(input, "keyword")
		if err != nil {
			return nil, err
		}
		query.Set("word", keyword)
		limit := 10
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			limit = value
		}
		page := 1
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			page = value
		}
		query.Set("num", strconv.Itoa(limit))
		query.Set("page", strconv.Itoa(page))
	case "tianapi.get_number_fortune":
		value, err := providers.ProviderInputString(input, "number")
		if err != nil {
			return nil, err
		}
		query.Set("number", value)
	case "tianapi.get_solar_term":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		query.Set("word", name)
		if value, ok, err := providers.ProviderOptionalInt(input, "year"); err != nil {
			return nil, err
		} else if ok {
			query.Set("year", strconv.Itoa(value))
		}
	case "tianapi.query_holidays":
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		mode := strings.TrimSpace(providers.ProviderOptionalString(input, "queryType"))
		if mode == "" {
			mode = "dates"
		}
		types := map[string]string{"dates": "0", "year": "1", "month": "2", "range": "3"}
		queryType, ok := types[mode]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queryType must be dates, year, month or range.")
		}
		query.Set("date", date)
		query.Set("type", queryType)
		includeFestivals, _, err := providers.ProviderOptionalBool(input, "includeFestivals")
		if err != nil {
			return nil, err
		}
		if includeFestivals {
			query.Set("mode", "1")
		} else {
			query.Set("mode", "0")
		}
	}

	return query, nil
}

func tianapiNormalizeSign(value string) (string, string, bool) {
	sign := strings.ToLower(strings.TrimSpace(value))
	for english, pair := range tianapiSigns {
		if sign == english || sign == pair[1] || sign == pair[1]+"座" {
			return pair[0], pair[1], true
		}
	}

	return "", "", false
}

func tianapiCheckDateYear(value string, minYear, maxYear int) error {
	parts := strings.Split(value, "-")
	if len(parts) != 3 {
		return contract.Errorf(contract.ErrInvalidInput, "date must be a valid YYYY-MM-DD Gregorian date.")
	}
	year, err := strconv.Atoi(parts[0])
	if err != nil || year < minYear || year > maxYear {
		return contract.Errorf(contract.ErrInvalidInput, "date year must be between %d and %d.", minYear, maxYear)
	}
	return nil
}
