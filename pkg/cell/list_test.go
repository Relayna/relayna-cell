package cell

import (
	"strings"
	"testing"
)

func TestListOptions(t *testing.T) {
	for _, o := range []ListOptions{{}, {State: "active", After: "a_b~c.d-e", Limit: 1}, {State: "interrupted", Limit: MaxListLimit}} {
		if err := o.Validate(); err != nil {
			t.Errorf("%+v: %v", o, err)
		}
	}
	for _, o := range []ListOptions{{Limit: -1}, {Limit: MaxListLimit + 1}, {State: "ready"}, {After: "a\nb"}, {After: strings.Repeat("x", 129)}} {
		if err := o.Validate(); err == nil {
			t.Errorf("accepted %+v", o)
		}
	}
}
