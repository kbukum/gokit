package authz

import (
	"errors"
	"fmt"
)

// validate rejects rules that could never match, which would silently disable a deny policy.
func (p Policy) validate() error {
	if p.Effect != EffectAllow && p.Effect != EffectDeny {
		return fmt.Errorf("unknown effect %q", p.Effect)
	}
	if len(p.Actions) == 0 || len(p.Resources) == 0 {
		return errors.New("actions and resources are required")
	}
	for _, c := range p.Conditions {
		if err := c.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c Condition) validate() error {
	if !c.Source.valid() || c.Key == "" {
		return fmt.Errorf("condition needs a known source and a key, got %q %q", c.Source, c.Key)
	}
	compares := c.CompareSource != "" || c.CompareKey != ""
	if compares && (!c.CompareSource.valid() || c.CompareKey == "" || len(c.Values) > 0) {
		return fmt.Errorf("condition on %q: a comparison needs a known source and key, and no values", c.Key)
	}
	switch c.Operator {
	case OperatorEquals, OperatorNotEquals:
		if !compares && len(c.Values) != 1 {
			return fmt.Errorf("condition on %q: %s needs exactly one value", c.Key, c.Operator)
		}
	case OperatorOneOf:
		if !compares && len(c.Values) == 0 {
			return fmt.Errorf("condition on %q: one_of needs values", c.Key)
		}
	default:
		return fmt.Errorf("condition on %q: unknown operator %q", c.Key, c.Operator)
	}
	return nil
}

func (s AttributeSource) valid() bool {
	switch s {
	case AttributeSourceSubject, AttributeSourceResource, AttributeSourceContext:
		return true
	default:
		return false
	}
}
