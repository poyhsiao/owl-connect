package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const graphhopperAPIBaseURL = "https://graphhopper.com"

type graphhopperExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGraphHopperExecutor() *graphhopperExecutor {
	return &graphhopperExecutor{client: http.DefaultClient, baseURL: graphhopperAPIBaseURL}
}

var graphhopperActionSpecs = map[string]providers.ActionSpec{
	"graphhopper.calculate_route":   {Method: http.MethodGet, Path: "/api/1/route", Query: []providers.ActionField{{Name: "point", Input: "point", Kind: providers.ActionStringSlice, Required: true}, {Name: "profile", Input: "profile"}, {Name: "locale", Input: "locale"}, {Name: "point_hint", Input: "pointHint", Kind: providers.ActionCSV}, {Name: "snap_prevention", Input: "snapPrevention", Kind: providers.ActionCSV}, {Name: "curbside", Input: "curbside", Kind: providers.ActionCSV}, {Name: "details", Input: "details", Kind: providers.ActionCSV}, {Name: "optimize", Input: "optimize", Kind: providers.ActionBool}, {Name: "instructions", Input: "instructions", Kind: providers.ActionBool}, {Name: "calc_points", Input: "calcPoints", Kind: providers.ActionBool}, {Name: "points_encoded", Input: "pointsEncoded", Kind: providers.ActionBool}, {Name: "elevation", Input: "elevation", Kind: providers.ActionBool}, {Name: "debug", Input: "debug", Kind: providers.ActionBool}, {Name: "ch.disable", Input: "chDisable", Kind: providers.ActionBool}, {Name: "heading", Input: "heading", Kind: providers.ActionCSV}, {Name: "heading_penalty", Input: "headingPenalty", Kind: providers.ActionNumber}, {Name: "pass_through", Input: "passThrough", Kind: providers.ActionBool}, {Name: "algorithm", Input: "algorithm", Enum: []string{"round_trip", "alternative_route"}}, {Name: "round_trip.distance", Input: "roundTripDistance", Kind: providers.ActionNumber}, {Name: "round_trip.seed", Input: "roundTripSeed", Kind: providers.ActionNumber}, {Name: "alternative_route.max_paths", Input: "alternativeRouteMaxPaths", Kind: providers.ActionNumber}, {Name: "alternative_route.max_weight_factor", Input: "alternativeRouteMaxWeightFactor", Kind: providers.ActionNumber}, {Name: "alternative_route.max_share_factor", Input: "alternativeRouteMaxShareFactor", Kind: providers.ActionNumber}}},
	"graphhopper.compute_isochrone": {Method: http.MethodGet, Path: "/api/1/isochrone", Query: []providers.ActionField{{Name: "point", Input: "point", Required: true}, {Name: "profile", Input: "profile"}, {Name: "time_limit", Input: "timeLimit", Kind: providers.ActionNumber}, {Name: "distance_limit", Input: "distanceLimit", Kind: providers.ActionNumber}, {Name: "buckets", Input: "buckets", Kind: providers.ActionNumber}, {Name: "reverse_flow", Input: "reverseFlow", Kind: providers.ActionBool}}},
	"graphhopper.compute_matrix":    {Method: http.MethodGet, Path: "/api/1/matrix", Query: []providers.ActionField{{Name: "point", Input: "point", Kind: providers.ActionStringSlice}, {Name: "from_point", Input: "fromPoint", Kind: providers.ActionStringSlice}, {Name: "to_point", Input: "toPoint", Kind: providers.ActionStringSlice}, {Name: "profile", Input: "profile"}, {Name: "point_hint", Input: "pointHint", Kind: providers.ActionCSV}, {Name: "from_point_hint", Input: "fromPointHint", Kind: providers.ActionCSV}, {Name: "to_point_hint", Input: "toPointHint", Kind: providers.ActionCSV}, {Name: "snap_prevention", Input: "snapPrevention", Kind: providers.ActionCSV}, {Name: "curbside", Input: "curbside", Kind: providers.ActionCSV}, {Name: "from_curbside", Input: "fromCurbside", Kind: providers.ActionCSV}, {Name: "to_curbside", Input: "toCurbside", Kind: providers.ActionCSV}, {Name: "out_array", Input: "outArray", Kind: providers.ActionCSV}, {Name: "fail_fast", Input: "failFast", Kind: providers.ActionBool}}},
	"graphhopper.geocode":           {Method: http.MethodGet, Path: "/api/1/geocode", Query: []providers.ActionField{{Name: "q", Input: "q"}, {Name: "point", Input: "point"}, {Name: "reverse", Input: "reverse", Kind: providers.ActionBool}, {Name: "locale", Input: "locale"}, {Name: "limit", Input: "limit", Kind: providers.ActionNumber}, {Name: "provider", Input: "provider"}, {Name: "debug", Input: "debug", Kind: providers.ActionBool}}},
	"graphhopper.list_profiles":     {Method: http.MethodGet, Path: "/api/1/profiles"},
}

func (e *graphhopperExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := graphhopperActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GraphHopper", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "graphhopper.geocode":
		q := providers.ProviderOptionalString(req.Input, "q")
		point := providers.ProviderOptionalString(req.Input, "point")
		reverse, _ := req.Input["reverse"].(bool)
		if reverse {
			if point == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "point is required when reverse is true.")
			}
			if q != "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "q must be omitted when reverse is true.")
			}
		} else if q == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "q is required for forward geocoding.")
		}
	case "graphhopper.compute_matrix":
		point := providers.ProviderStringListQuery(req.Input["point"])
		fromPoint := providers.ProviderStringListQuery(req.Input["fromPoint"])
		toPoint := providers.ProviderStringListQuery(req.Input["toPoint"])
		if point != "" && (fromPoint != "" || toPoint != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "point cannot be combined with fromPoint or toPoint.")
		}
		if point == "" && (fromPoint == "" || toPoint == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "provide either point or both fromPoint and toPoint.")
		}
	case "graphhopper.compute_isochrone":
		if _, ok := req.Input["timeLimit"]; ok {
			if _, other := req.Input["distanceLimit"]; other {
				return nil, contract.Errorf(contract.ErrInvalidInput, "timeLimit and distanceLimit cannot be provided together.")
			}
		}
	}
	specCopy := spec
	specCopy.Query = append(specCopy.Query, providers.ActionField{Name: auth.QueryName, Kind: providers.ActionConst, Const: auth.QueryValue})
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, specCopy, req.Input, nil, secret)

}
