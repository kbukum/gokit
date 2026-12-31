package authz

import (
	"fmt"
	"slices"
)

// Attributes holds request, subject, or resource attributes for ABAC evaluation.
type Attributes map[string]string

// Subject is the caller being authorized.
type Subject struct {
	ID         string     `json:"id"`
	Roles      []string   `json:"roles"`
	Attributes Attributes `json:"attributes"`
}

// Resource is the target being accessed.
type Resource struct {
	Type       string     `json:"resource_type"`
	ID         string     `json:"id"`
	Attributes Attributes `json:"attributes"`
}

// Request is the canonical authorization input.
type Request struct {
	Subject  Subject    `json:"subject"`
	Resource Resource   `json:"resource"`
	Action   string     `json:"action"`
	Context  Attributes `json:"context"`
}

// Permission is an RBAC grant with wildcard-capable resource/action matching.
type Permission struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

// Matches reports whether the permission covers the requested resource/action.
func (p Permission) Matches(resource, action string) bool {
	return MatchPattern(p.Resource, resource) && MatchPattern(p.Action, action)
}

// Role defines an RBAC role and any inherited parent roles.
type Role struct {
	Name        string       `json:"name"`
	Inherits    []string     `json:"inherits"`
	Permissions []Permission `json:"permissions"`
}

// Effect determines the result of a policy match.
type Effect string

const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
)

// AttributeSource selects where a condition reads a value from.
type AttributeSource string

const (
	AttributeSourceSubject  AttributeSource = "subject"
	AttributeSourceResource AttributeSource = "resource"
	AttributeSourceContext  AttributeSource = "context"
)

// Operator defines the supported ABAC comparison.
type Operator string

const (
	OperatorEquals    Operator = "equals"
	OperatorNotEquals Operator = "not_equals"
	OperatorOneOf     Operator = "one_of"
)

// Condition compares a source attribute against literal values or another attribute.
type Condition struct {
	Source        AttributeSource `json:"source"`
	Key           string          `json:"key"`
	Operator      Operator        `json:"operator"`
	Values        []string        `json:"values"`
	CompareSource AttributeSource `json:"compare_source,omitempty"`
	CompareKey    string          `json:"compare_key,omitempty"`
}

// Policy is an ABAC rule evaluated alongside RBAC grants.
type Policy struct {
	Name       string      `json:"name"`
	Effect     Effect      `json:"effect"`
	Actions    []string    `json:"actions"`
	Resources  []string    `json:"resources"`
	Conditions []Condition `json:"conditions"`
}

// Decision is the authorization result.
type Decision struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// Engine evaluates RBAC role grants and ABAC policies with explicit default-deny semantics.
type Engine struct {
	roles    map[string]Role
	policies []Policy
}

// NewEngine constructs an authorization engine. Inputs are deep-copied
// so callers cannot mutate engine state after construction.
func NewEngine(roles []Role, policies []Policy) (*Engine, error) {
	roleIndex := make(map[string]Role, len(roles))
	for _, role := range roles {
		if role.Name == "" {
			return nil, fmt.Errorf("authz: role name is required")
		}
		if _, exists := roleIndex[role.Name]; exists {
			return nil, fmt.Errorf("authz: duplicate role %q", role.Name)
		}
		roleIndex[role.Name] = Role{
			Name:        role.Name,
			Inherits:    slices.Clone(role.Inherits),
			Permissions: slices.Clone(role.Permissions),
		}
	}
	copiedPolicies := make([]Policy, len(policies))
	for i, p := range policies {
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("authz: policy %q: %s", p.Name, err.Error())
		}
		conditions := make([]Condition, len(p.Conditions))
		for j, condition := range p.Conditions {
			conditions[j] = Condition{
				Source:        condition.Source,
				Key:           condition.Key,
				Operator:      condition.Operator,
				Values:        slices.Clone(condition.Values),
				CompareSource: condition.CompareSource,
				CompareKey:    condition.CompareKey,
			}
		}
		copiedPolicies[i] = Policy{
			Name:       p.Name,
			Effect:     p.Effect,
			Actions:    slices.Clone(p.Actions),
			Resources:  slices.Clone(p.Resources),
			Conditions: conditions,
		}
	}
	return &Engine{
		roles:    roleIndex,
		policies: copiedPolicies,
	}, nil
}

// Authorize evaluates the request. Deny policies override allow decisions.
// A deny policy applies unless a condition is proven false, so a missing attribute cannot disable it.
func (e *Engine) Authorize(req Request) Decision {
	for _, policy := range e.policies {
		if policy.Effect == EffectDeny && policy.matches(req, true) {
			return Decision{Allowed: false, Reason: "denied by policy: " + policy.Name}
		}
	}

	if e.roleAllows(req, req.Subject.Roles, map[string]struct{}{}) {
		return Decision{Allowed: true, Reason: "allowed by role grant"}
	}

	for _, policy := range e.policies {
		if policy.Effect == EffectAllow && policy.matches(req, false) {
			return Decision{Allowed: true, Reason: "allowed by policy: " + policy.Name}
		}
	}

	return Decision{Allowed: false, Reason: "default deny"}
}

// Allowed is a convenience helper for boolean-only call sites.
func (e *Engine) Allowed(req Request) bool {
	return e.Authorize(req).Allowed
}

func (e *Engine) roleAllows(req Request, roleNames []string, visited map[string]struct{}) bool {
	for _, roleName := range roleNames {
		if _, seen := visited[roleName]; seen {
			continue
		}
		visited[roleName] = struct{}{}

		role, ok := e.roles[roleName]
		if !ok {
			continue
		}
		for _, permission := range role.Permissions {
			if permission.Matches(req.Resource.Type, req.Action) {
				return true
			}
		}
		if e.roleAllows(req, role.Inherits, visited) {
			return true
		}
	}
	return false
}

// matches reports whether p applies to req. unknown decides conditions whose attributes are missing.
func (p Policy) matches(req Request, unknown bool) bool {
	if !matchPolicyDimension(p.Resources, req.Resource.Type) || !matchPolicyDimension(p.Actions, req.Action) {
		return false
	}
	for _, condition := range p.Conditions {
		matched, known := condition.evaluate(req)
		if !known {
			matched = unknown
		}
		if !matched {
			return false
		}
	}
	return true
}

func matchPolicyDimension(patterns []string, value string) bool {
	if len(patterns) == 0 {
		return false
	}
	return MatchAny(patterns, value)
}

// evaluate reports the comparison result, and false when an attribute is missing. NewEngine validated the shape.
func (c Condition) evaluate(req Request) (matched, known bool) {
	actual, ok := attributeValue(req, c.Source, c.Key)
	if !ok {
		return false, false
	}

	expected := c.Values
	if c.CompareSource != "" {
		other, found := attributeValue(req, c.CompareSource, c.CompareKey)
		if !found {
			return false, false
		}
		expected = []string{other}
	}

	switch c.Operator {
	case OperatorEquals:
		return actual == expected[0], true
	case OperatorNotEquals:
		return actual != expected[0], true
	case OperatorOneOf:
		return slices.Contains(expected, actual), true
	default:
		return false, false
	}
}

func attributeValue(req Request, source AttributeSource, key string) (string, bool) {
	switch source {
	case AttributeSourceSubject:
		if key == "id" {
			return req.Subject.ID, req.Subject.ID != ""
		}
		value, ok := req.Subject.Attributes[key]
		return value, ok
	case AttributeSourceResource:
		switch key {
		case "id":
			return req.Resource.ID, req.Resource.ID != ""
		case "type":
			return req.Resource.Type, req.Resource.Type != ""
		default:
			value, ok := req.Resource.Attributes[key]
			return value, ok
		}
	case AttributeSourceContext:
		value, ok := req.Context[key]
		return value, ok
	default:
		return "", false
	}
}
