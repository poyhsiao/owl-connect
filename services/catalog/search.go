package catalog

import (
	"sort"
	"strings"
	"unicode"
)

// ActionSearchOptions narrows and bounds one action catalog search.
type ActionSearchOptions struct {
	Query   string
	Service string
	Limit   int
}

// ActionSearchResult is the catalog subset returned by action search.
type ActionSearchResult struct {
	ID            string         `json:"id"`
	Service       string         `json:"service"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	OperationType string         `json:"operationType,omitempty"`
	InputSchema   map[string]any `json:"inputSchema,omitempty"`
	OutputSchema  map[string]any `json:"outputSchema,omitempty"`
}

// SearchActions ranks ready actions matching every query term against service,
// name and description. Unmigrated providers are never visible (ADR-0004).
func (c *Catalog) SearchActions(opts ActionSearchOptions) []ActionSearchResult {
	terms := strings.FieldsFunc(strings.ToLower(opts.Query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	limit := opts.Limit
	if limit < 1 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	type scored struct {
		result ActionSearchResult
		score  int
	}
	matches := make([]scored, 0)
	for _, a := range c.Actions() {
		p, ok := c.Provider(a.Service)
		if !ok || p.Executor == nil {
			continue
		}
		if opts.Service != "" && a.Service != opts.Service {
			continue
		}
		service, name, desc := strings.ToLower(a.Service), strings.ToLower(a.Name), strings.ToLower(a.Description)
		score := 0
		matched := true
		for _, term := range terms {
			termScore := 0
			if strings.Contains(service, term) {
				termScore += 3
			}
			if name == term {
				termScore += 10
			} else if strings.Contains(name, term) {
				termScore += 2
			}
			if service == term {
				termScore += 8
			}
			if strings.Contains(desc, term) {
				termScore++
			}
			if termScore == 0 {
				matched = false
				break
			}
			score += termScore
		}
		if !matched {
			continue
		}
		matches = append(matches, scored{result: ActionSearchResult{
			ID:            a.ID,
			Service:       a.Service,
			Name:          a.Name,
			Description:   a.Description,
			OperationType: a.OperationType,
			InputSchema:   a.InputSchema,
			OutputSchema:  a.OutputSchema,
		}, score: score})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].result.ID < matches[j].result.ID
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	results := make([]ActionSearchResult, 0, len(matches))
	for _, m := range matches {
		results = append(results, m.result)
	}

	return results
}
