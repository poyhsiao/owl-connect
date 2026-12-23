package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const builtwithBaseURL = "https://api.builtwith.com"

// builtwithExecutor implements the BuiltWith domain lookup actions.
type builtwithExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBuiltwithExecutor() *builtwithExecutor {
	return &builtwithExecutor{client: http.DefaultClient, baseURL: builtwithBaseURL}
}

func (e *builtwithExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "builtwith.lookup_domain_profile", "builtwith.lookup_domain_summary",
		"builtwith.lookup_redirect_history", "builtwith.lookup_social_profiles",
		"builtwith.get_domain_recommendations":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BuiltWith", providers.APIKeyQuery("KEY"))
	if err != nil {
		return nil, err
	}
	lookup, err := providers.ProviderInputString(req.Input, "lookup")
	if err != nil {
		return nil, err
	}
	lookup = strings.TrimSpace(lookup)
	if lookup == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "lookup is required.")
	}

	path := "/v22/api.json"
	query := url.Values{}
	switch req.ActionID {
	case "builtwith.lookup_domain_summary":
		path = "/free1/api.json"
	case "builtwith.lookup_redirect_history":
		path = "/redirect1/api.json"
	case "builtwith.lookup_social_profiles":
		path = "/social1/api.json"
	case "builtwith.get_domain_recommendations":
		path = "/rec1/api.json"
	case "builtwith.lookup_domain_profile":
		query.Set("NOPII", "yes")
		if value, ok := req.Input["includeMeta"].(bool); !ok || !value {
			query.Set("NOMETA", "yes")
		}
		if value, ok := req.Input["includeLiveOnly"].(bool); ok && value {
			query.Set("LIVEONLY", "yes")
		}
	}
	query.Set("LOOKUP", lookup)
	query.Set(auth.QueryName, auth.QueryValue)

	payload, err := e.request(ctx, path, query, secret)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "builtwith.lookup_domain_profile":
		return builtwithNormalizeDomainProfile(payload)
	case "builtwith.lookup_domain_summary":
		return builtwithNormalizeDomainSummary(payload)
	case "builtwith.lookup_redirect_history":
		return builtwithNormalizeRedirectHistory(payload)
	case "builtwith.lookup_social_profiles":
		return builtwithNormalizeSocialLookup(payload)
	default:
		return builtwithNormalizeRecommendations(payload)
	}
}

func (e *builtwithExecutor) request(ctx context.Context, path string, query url.Values, secret string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := builtwithPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(builtwithMapError(status, builtwithErrorMessage(payload)), secret)
	}
	if errors := builtwithNormalizeErrors(payload); len(errors) > 0 {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", errors[0].(map[string]any)["message"]), secret)
	}

	return payload, nil
}

func builtwithPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		return payload
	}

	return map[string]any{"Message": text}
}

func builtwithMapError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status >= 500 {
		return providers.ProviderStatusError(status, message)
	}

	return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
}

func builtwithErrorMessage(payload any) string {
	if errors := builtwithNormalizeErrors(payload); len(errors) > 0 {
		return errors[0].(map[string]any)["message"].(string)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "BuiltWith request failed"
	}
	for _, key := range []string{"Message", "message", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && text != "" {
			return text
		}
	}

	return "BuiltWith request failed"
}

func builtwithNormalizeErrors(payload any) []any {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := record["Errors"].([]any)
	if !ok {
		raw, ok = record["errors"].([]any)
	}
	if !ok {
		return nil
	}
	var out []any
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		message := builtwithOptionalString(entry["Message"])
		if message == "" {
			message = builtwithOptionalString(entry["message"])
		}
		if message == "" {
			message = builtwithOptionalString(entry["error"])
		}
		if message == "" {
			continue
		}
		normalized := map[string]any{"message": message}
		if code, ok := builtwithOptionalNumber(entry["Code"]); ok {
			normalized["code"] = code
		} else if code, ok := builtwithOptionalNumber(entry["code"]); ok {
			normalized["code"] = code
		}
		out = append(out, normalized)
	}

	return out
}

func builtwithNormalizeDomainProfile(payload any) (any, error) {
	record, err := builtwithRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	rawResults, ok := record["Results"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BuiltWith returned invalid Results")
	}
	results := make([]any, 0, len(rawResults))
	for index, item := range rawResults {
		result, err := builtwithRequiredObject(item, "Results["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		normalized, err := builtwithNormalizeDomainResult(result)
		if err != nil {
			return nil, err
		}
		results = append(results, normalized)
	}

	errors := builtwithNormalizeErrors(record)
	if errors == nil {
		errors = []any{}
	}

	return map[string]any{"results": results, "errors": errors}, nil
}

func builtwithNormalizeDomainResult(record map[string]any) (map[string]any, error) {
	lookup, err := builtwithRequiredString(record["Lookup"], "Lookup")
	if err != nil {
		return nil, err
	}
	firstIndexed, err := builtwithRequiredNumber(record["FirstIndexed"], "FirstIndexed")
	if err != nil {
		return nil, err
	}
	lastIndexed, err := builtwithRequiredNumber(record["LastIndexed"], "LastIndexed")
	if err != nil {
		return nil, err
	}
	paths := []any{}
	var spendHistory any
	var spend any
	if result, ok := record["Result"].(map[string]any); ok {
		if value, ok := builtwithOptionalNumber(result["Spend"]); ok {
			spend = value
		}
		if history := builtwithNormalizeSpendHistory(result["SpendHistory"]); history != nil {
			spendHistory = history
		}
		paths = builtwithNormalizeDomainPaths(result["Paths"])
	}

	out := map[string]any{"lookup": lookup, "firstIndexed": firstIndexed, "lastIndexed": lastIndexed, "paths": paths}
	if value, ok := builtwithOptionalNumber(record["SalesRevenue"]); ok {
		out["salesRevenue"] = value
	}
	if value := builtwithOptionalString(record["IsDB"]); value != "" {
		out["isDb"] = value
	}
	if spend != nil {
		out["spend"] = spend
	}
	if spendHistory != nil {
		out["spendHistory"] = spendHistory
	}
	if meta, ok := record["Meta"].(map[string]any); ok {
		out["meta"] = builtwithNormalizeDomainMeta(meta)
	}
	if attributes := builtwithNormalizeNumericRecord(record["Attributes"]); attributes != nil {
		out["attributes"] = attributes
	}

	return out, nil
}

func builtwithNormalizeSpendHistory(value any) []any {
	items := builtwithObjectArray(value)
	if items == nil {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		date, ok := builtwithOptionalNumber(item["D"])
		if !ok {
			date, ok = builtwithOptionalNumber(item["date"])
		}
		if !ok {
			continue
		}
		spend, ok := builtwithOptionalNumber(item["S"])
		if !ok {
			spend, ok = builtwithOptionalNumber(item["spend"])
		}
		if !ok {
			continue
		}
		out = append(out, map[string]any{"date": date, "spend": spend})
	}

	return out
}

func builtwithNormalizeDomainPaths(value any) []any {
	items := builtwithObjectArray(value)
	if items == nil {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		domain, err := builtwithRequiredString(item["Domain"], "Domain")
		if err != nil {
			domain = ""
		}
		pathURL, err := builtwithRequiredString(item["Url"], "Url")
		if err != nil {
			pathURL = ""
		}
		path := map[string]any{"domain": domain, "url": pathURL, "technologies": builtwithNormalizeTechnologies(item["Technologies"])}
		if value := builtwithOptionalString(item["SubDomain"]); value != "" {
			path["subdomain"] = value
		}
		if value, ok := builtwithOptionalNumber(item["FirstIndexed"]); ok {
			path["firstIndexed"] = value
		}
		if value, ok := builtwithOptionalNumber(item["LastIndexed"]); ok {
			path["lastIndexed"] = value
		}
		out = append(out, path)
	}

	return out
}

func builtwithNormalizeTechnologies(value any) []any {
	items := builtwithObjectArray(value)
	if items == nil {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		name, err := builtwithRequiredString(item["Name"], "Name")
		if err != nil {
			name = ""
		}
		technology := map[string]any{"name": name}
		if value := builtwithOptionalString(item["Description"]); value != "" {
			technology["description"] = value
		}
		if value := builtwithOptionalString(item["Link"]); value != "" {
			technology["link"] = value
		}
		if value := builtwithOptionalString(item["Parent"]); value != "" {
			technology["parent"] = value
		}
		if value := builtwithOptionalString(item["Tag"]); value != "" {
			technology["tag"] = value
		}
		if categories := builtwithOptionalStringArray(item["Categories"]); categories != nil {
			technology["categories"] = categories
		}
		if value, ok := builtwithOptionalNumber(item["FirstDetected"]); ok {
			technology["firstDetected"] = value
		}
		if value, ok := builtwithOptionalNumber(item["LastDetected"]); ok {
			technology["lastDetected"] = value
		}
		if value := builtwithOptionalString(item["IsPremium"]); value != "" {
			technology["isPremium"] = value
		}
		out = append(out, technology)
	}

	return out
}

func builtwithNormalizeDomainMeta(record map[string]any) map[string]any {
	out := map[string]any{}
	for key, name := range map[string]string{
		"CompanyName": "companyName", "Country": "country", "State": "state", "City": "city",
		"Postcode": "postcode", "Vertical": "vertical",
	} {
		if value := builtwithOptionalString(record[key]); value != "" {
			out[name] = value
		}
	}
	for key, name := range map[string]string{"Majestic": "majestic", "ARank": "aRank", "QRank": "qRank", "Umbrella": "umbrella"} {
		if value, ok := builtwithOptionalNumber(record[key]); ok {
			out[name] = value
		}
	}
	if social := builtwithOptionalStringArray(record["Social"]); social != nil {
		out["social"] = social
	}

	return out
}

func builtwithNormalizeNumericRecord(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for key, field := range record {
		if number, ok := field.(float64); ok {
			out[key] = number
		}
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

func builtwithNormalizeDomainSummary(payload any) (any, error) {
	record, err := builtwithRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	domain, err := builtwithRequiredString(record["domain"], "domain")
	if err != nil {
		return nil, err
	}
	first, err := builtwithRequiredNumber(record["first"], "first")
	if err != nil {
		return nil, err
	}
	last, err := builtwithRequiredNumber(record["last"], "last")
	if err != nil {
		return nil, err
	}
	groups := []any{}
	for _, item := range builtwithObjectArray(record["groups"]) {
		name, err := builtwithRequiredString(item["name"], "groups[].name")
		if err != nil {
			return nil, err
		}
		live, err := builtwithRequiredNumber(item["live"], "groups[].live")
		if err != nil {
			return nil, err
		}
		dead, err := builtwithRequiredNumber(item["dead"], "groups[].dead")
		if err != nil {
			return nil, err
		}
		latest, err := builtwithRequiredNumber(item["latest"], "groups[].latest")
		if err != nil {
			return nil, err
		}
		oldest, err := builtwithRequiredNumber(item["oldest"], "groups[].oldest")
		if err != nil {
			return nil, err
		}
		categories := []any{}
		for _, category := range builtwithObjectArray(item["categories"]) {
			categoryName, err := builtwithRequiredString(category["name"], "groups[].categories[].name")
			if err != nil {
				return nil, err
			}
			categoryLive, err := builtwithRequiredNumber(category["live"], "groups[].categories[].live")
			if err != nil {
				return nil, err
			}
			categoryDead, err := builtwithRequiredNumber(category["dead"], "groups[].categories[].dead")
			if err != nil {
				return nil, err
			}
			categoryLatest, err := builtwithRequiredNumber(category["latest"], "groups[].categories[].latest")
			if err != nil {
				return nil, err
			}
			categoryOldest, err := builtwithRequiredNumber(category["oldest"], "groups[].categories[].oldest")
			if err != nil {
				return nil, err
			}
			categories = append(categories, map[string]any{
				"name": categoryName, "live": categoryLive, "dead": categoryDead,
				"latest": categoryLatest, "oldest": categoryOldest,
			})
		}
		groups = append(groups, map[string]any{
			"name": name, "live": live, "dead": dead, "latest": latest, "oldest": oldest, "categories": categories,
		})
	}

	return map[string]any{"domain": domain, "firstIndexed": first, "lastIndexed": last, "groups": groups}, nil
}

func builtwithNormalizeRedirectHistory(payload any) (any, error) {
	record, err := builtwithRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	lookup, err := builtwithRequiredString(record["Lookup"], "Lookup")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"lookup":   lookup,
		"inbound":  builtwithNormalizeRedirectEntries(record["Inbound"]),
		"outbound": builtwithNormalizeRedirectEntries(record["Outbound"]),
	}, nil
}

func builtwithNormalizeRedirectEntries(value any) []any {
	out := []any{}
	for _, item := range builtwithObjectArray(value) {
		domain, err := builtwithRequiredString(item["Domain"], "Domain")
		if err != nil {
			domain = ""
		}
		firstDetected, err := builtwithRequiredString(item["FirstDetected"], "FirstDetected")
		if err != nil {
			firstDetected = ""
		}
		lastDetected, err := builtwithRequiredString(item["LastDetected"], "LastDetected")
		if err != nil {
			lastDetected = ""
		}
		out = append(out, map[string]any{"domain": domain, "firstDetected": firstDetected, "lastDetected": lastDetected})
	}

	return out
}

func builtwithNormalizeSocialLookup(payload any) (any, error) {
	record, err := builtwithRequiredObject(payload, "payload")
	if err != nil {
		return nil, err
	}
	socialsRecord, _ := record["Socials"].(map[string]any)
	socials := []any{}
	for _, item := range builtwithObjectArray(socialsRecord["Social"]) {
		name, err := builtwithRequiredString(item["Name"], "Socials.Social[].Name")
		if err != nil {
			return nil, err
		}
		results := []any{}
		for _, result := range builtwithObjectArray(item["Results"]) {
			socialURL, err := builtwithRequiredString(result["SocialUrl"], "Results[].SocialUrl")
			if err != nil {
				return nil, err
			}
			domains := []any{}
			for _, domain := range builtwithObjectArray(result["Domains"]) {
				root, err := builtwithRequiredString(domain["Root"], "Domains[].Root")
				if err != nil {
					return nil, err
				}
				rank, err := builtwithRequiredNumber(domain["BuiltWithRank"], "Domains[].BuiltWithRank")
				if err != nil {
					return nil, err
				}
				domains = append(domains, map[string]any{"root": root, "builtWithRank": rank})
			}
			results = append(results, map[string]any{"socialUrl": socialURL, "domains": domains})
		}
		socials = append(socials, map[string]any{"name": name, "results": results})
	}

	return map[string]any{"socials": socials}, nil
}

func builtwithNormalizeRecommendations(payload any) (any, error) {
	var items []any
	if array, ok := payload.([]any); ok {
		items = array
	} else if record, ok := payload.(map[string]any); ok {
		if results, ok := record["Results"].([]any); ok {
			items = results
		} else if builtwithOptionalString(record["domain"]) != "" || record["tech"] != nil {
			items = []any{map[string]any{"Domain": record["domain"], "Compiled": record["compiled"], "Recommendations": record["tech"]}}
		}
	}

	results := make([]any, 0, len(items))
	for index, item := range items {
		record, err := builtwithRequiredObject(item, "results["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		normalized, err := builtwithNormalizeRecommendationResult(record)
		if err != nil {
			return nil, err
		}
		results = append(results, normalized)
	}

	return map[string]any{"results": results}, nil
}

func builtwithNormalizeRecommendationResult(record map[string]any) (map[string]any, error) {
	domain := builtwithOptionalString(record["Domain"])
	if domain == "" {
		domain = builtwithOptionalString(record["domain"])
	}
	if domain == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BuiltWith returned invalid domain")
	}
	var recommendations []any
	for _, key := range []string{"Recommendations", "recommendations", "tech"} {
		if array, ok := record[key].([]any); ok {
			recommendations = array
			break
		}
	}

	out := map[string]any{"domain": domain, "recommendations": []any{}}
	if compiled := builtwithOptionalString(record["Compiled"]); compiled != "" {
		out["compiled"] = compiled
	} else if compiled := builtwithOptionalString(record["compiled"]); compiled != "" {
		out["compiled"] = compiled
	}
	normalized := make([]any, 0, len(recommendations))
	for index, item := range recommendations {
		recommendation, err := builtwithRequiredObject(item, "recommendations["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		name, err := builtwithRequiredString(recommendation["name"], "recommendations[].name")
		if err != nil {
			return nil, err
		}
		link, err := builtwithRequiredString(recommendation["link"], "recommendations[].link")
		if err != nil {
			return nil, err
		}
		tag, err := builtwithRequiredString(recommendation["tag"], "recommendations[].tag")
		if err != nil {
			return nil, err
		}
		stars, err := builtwithRequiredNumber(recommendation["stars"], "recommendations[].stars")
		if err != nil {
			return nil, err
		}
		match, err := builtwithRequiredNumber(recommendation["match"], "recommendations[].match")
		if err != nil {
			return nil, err
		}
		categories := builtwithOptionalStringArray(recommendation["categories"])
		if categories == nil {
			categories = []string{}
		}
		normalized = append(normalized, map[string]any{
			"name": name, "link": link, "tag": tag, "categories": categories, "stars": stars, "match": match,
		})
	}
	out["recommendations"] = normalized

	return out, nil
}

func builtwithRequiredObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BuiltWith returned invalid %s", field)
	}

	return record, nil
}

func builtwithObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func builtwithOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

func builtwithOptionalNumber(value any) (float64, bool) {
	number, ok := value.(float64)

	return number, ok
}

func builtwithRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "BuiltWith returned invalid %s", field)
	}

	return text, nil
}

func builtwithRequiredNumber(value any, field string) (float64, error) {
	number, ok := value.(float64)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "BuiltWith returned invalid %s", field)
	}

	return number, nil
}

func builtwithOptionalStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}
