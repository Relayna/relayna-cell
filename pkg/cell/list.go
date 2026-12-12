package cell

import (
	"fmt"
	"regexp"
)

const MaxListLimit = 1000

// ListOptions selects Cells in ascending ID order. Its zero value preserves
// the original unbounded list. After is the last returned ID, exclusive.
type ListOptions struct {
	State string
	After string
	Limit int
}

var listCursor = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

func (o ListOptions) Validate() error {
	switch o.State {
	case "", "active", "preparing", "running", "exited", "failed", "interrupted", "deleted":
	default:
		return fmt.Errorf("state must be active, preparing, running, exited, failed, interrupted or deleted")
	}
	if o.After != "" && !listCursor.MatchString(o.After) {
		return fmt.Errorf("after must be a Cell ID")
	}
	if o.Limit < 0 || o.Limit > MaxListLimit {
		return fmt.Errorf("limit must be 1–%d", MaxListLimit)
	}
	return nil
}
