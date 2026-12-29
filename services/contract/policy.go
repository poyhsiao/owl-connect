package contract

// PolicyCheck is one layer's evaluation evidence.
type PolicyCheck struct {
	Source  string `json:"source"`
	Outcome string `json:"outcome"`
	Rule    string `json:"rule,omitempty"`
}

// PolicyDecision describes why a runtime policy layer allowed or denied a
// subject. Execution errors still use policy_denied (BDD), while discovery and
// audit surfaces expose this structured decision evidence.
type PolicyDecision struct {
	Allowed bool          `json:"allowed"`
	Code    string        `json:"code,omitempty"`
	Message string        `json:"message,omitempty"`
	Checks  []PolicyCheck `json:"checks"`
}
