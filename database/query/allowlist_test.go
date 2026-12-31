package query

import (
	"net/url"
	"testing"
)

func TestEmptyFilterAllowListDeniesEveryField(t *testing.T) {
	t.Parallel()

	params := ParseFromRequest(makeRequest("filter="+url.QueryEscape("password_hash=like.a&role=eq.admin")), Config{})
	if len(params.Query.Conditions) != 0 {
		t.Fatalf("conditions = %+v, want none", params.Query.Conditions)
	}
}
