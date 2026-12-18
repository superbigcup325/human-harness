package model

import (
	"testing"
)

func TestIntentSchemaAllowsOnlyOneEnumField(t *testing.T) {
	for _, s := range []string{`{}`, `{"intent":"create"}`, `{"intent":"draft","chat":"oc_any"}`, `{"intent":"draft","intent":"summarize"}`, `{"intent":"draft"} {}`, `{"intent":null}`, `["draft"]`} {
		if x, e := decodeIntent(s); e == nil {
			t.Errorf("accepted %q as %q", s, x)
		}
	}
	if x, e := decodeIntent(`{"intent":"summarize"}`); e != nil || x != IntentSummarize {
		t.Fatal(x, e)
	}
}
