package authz

import (
	"errors"
	"strings"
	"testing"
)

func TestNewEngineRejectsRulesThatCannotWork(t *testing.T) {
	valid := Condition{Source: AttributeSourceContext, Key: "env", Operator: OperatorEquals, Values: []string{"prod"}}
	cases := map[string]func(*Policy){
		"mistyped effect":        func(p *Policy) { p.Effect = "Deny" },
		"missing actions":        func(p *Policy) { p.Actions = nil },
		"missing resources":      func(p *Policy) { p.Resources = nil },
		"mistyped operator":      func(p *Policy) { p.Conditions[0].Operator = "equal" },
		"mistyped source":        func(p *Policy) { p.Conditions[0].Source = "ctx" },
		"empty key":              func(p *Policy) { p.Conditions[0].Key = "" },
		"equals without a value": func(p *Policy) { p.Conditions[0].Values = nil },
		"equals with two values": func(p *Policy) { p.Conditions[0].Values = []string{"a", "b"} },
		"compare without a key":  func(p *Policy) { p.Conditions[0].Values, p.Conditions[0].CompareSource = nil, AttributeSourceSubject },
		"mistyped compare source": func(p *Policy) {
			p.Conditions[0].Values, p.Conditions[0].CompareSource, p.Conditions[0].CompareKey = nil, "x", "env"
		},
		"values and comparison": func(p *Policy) {
			p.Conditions[0].CompareSource, p.Conditions[0].CompareKey = AttributeSourceSubject, "env"
		},
	}
	for name, mutate := range cases {
		policy := Policy{Name: "p", Effect: EffectDeny, Actions: []string{"read"}, Resources: []string{"doc"}, Conditions: []Condition{valid}}
		mutate(&policy)
		if _, err := NewEngine(nil, []Policy{policy}); err == nil || !strings.Contains(err.Error(), `"p"`) {
			t.Errorf("%s: NewEngine error = %v", name, err)
		} else if errors.Unwrap(err) != nil {
			t.Errorf("%s: unexpected wrapped cause: %v", name, err)
		}
	}
}

func TestDenyRulesFailClosedOnMissingAttributes(t *testing.T) {
	engine, err := NewEngine(
		[]Role{{Name: "editor", Permissions: []Permission{{Resource: "doc", Action: "write"}}}},
		[]Policy{{Name: "frozen", Effect: EffectDeny, Actions: []string{"write"}, Resources: []string{"doc"}, Conditions: []Condition{
			{Source: AttributeSourceContext, Key: "window", Operator: OperatorEquals, Values: []string{"closed"}},
			{Source: AttributeSourceSubject, Key: "tier", Operator: OperatorNotEquals, CompareSource: AttributeSourceResource, CompareKey: "tier"},
		}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	request := func(context, subject, resource Attributes) Request {
		return Request{Subject: Subject{ID: "u", Roles: []string{"editor"}, Attributes: subject}, Resource: Resource{Type: "doc", Attributes: resource}, Action: "write", Context: context}
	}
	cases := map[string]struct {
		req   Request
		allow bool
	}{
		"everything missing":        {req: request(nil, nil, nil)},
		"window missing":            {req: request(nil, Attributes{"tier": "a"}, Attributes{"tier": "b"})},
		"compared value missing":    {req: request(Attributes{"window": "closed"}, Attributes{"tier": "a"}, nil)},
		"window open":               {req: request(Attributes{"window": "open"}, nil, nil), allow: true},
		"same tier disproves match": {req: request(Attributes{"window": "closed"}, Attributes{"tier": "a"}, Attributes{"tier": "a"}), allow: true},
	}
	for name, tc := range cases {
		if got := engine.Authorize(tc.req); got.Allowed != tc.allow {
			t.Errorf("%s: %+v, want allowed=%t", name, got, tc.allow)
		}
	}
}
