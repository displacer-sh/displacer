package controller

import (
	"context"
	"fmt"
	"strings"
)

// ApplyResult is what Apply did, item by item.
type ApplyResult struct {
	Done   []string `json:"done,omitempty"`   // the items' reasons
	Failed []string `json:"failed,omitempty"` // "id: error"
	Notes  []string `json:"notes,omitempty"`
}

// Apply carries out the advice items named by ID ("all" for every one),
// as they stand now: an ID no longer advised is reported, not guessed at.
// Fork and redeploy items are carried out together by one Sync, as sync
// does them, so callers and database sharers fork in one change.
func (c *Controller) Apply(ctx context.Context, ids []string) (ApplyResult, error) {
	items := c.Advise(ctx)
	byID := map[string]AdviceItem{}
	for _, a := range items {
		byID[a.ID] = a
	}
	var pick []AdviceItem
	if len(ids) == 1 && ids[0] == "all" {
		pick = items
	} else {
		for _, id := range ids {
			a, ok := byID[id]
			if !ok {
				return ApplyResult{}, fmt.Errorf("%s is not advised now (ask for the advice again)", id)
			}
			pick = append(pick, a)
		}
	}
	var res ApplyResult
	if len(pick) == 0 {
		res.Notes = append(res.Notes, "nothing is advised")
		return res, nil
	}
	if hasChanges(pick) {
		sr, err := c.Sync(ctx)
		if err != nil {
			res.Failed = append(res.Failed, "sync: "+err.Error())
		} else {
			res.Notes = append(res.Notes, sr.Notes...)
			for _, a := range pick {
				if a.Kind == AdviceChanged {
					res.Done = append(res.Done, a.Reason)
				}
			}
		}
	}
	for _, a := range pick {
		var err error
		switch a.Action {
		case ActUnfork:
			err = c.Unfork(ctx, a.Service)
		case ActPlace:
			var pr PlaceResult
			pr, err = c.Place(ctx, a.Service, a.To)
			res.Notes = append(res.Notes, pr.Notes...)
		default:
			continue
		}
		if err != nil {
			res.Failed = append(res.Failed, a.ID+": "+err.Error())
			continue
		}
		res.Done = append(res.Done, a.Reason)
	}
	return res, nil
}

func hasChanges(items []AdviceItem) bool {
	for _, a := range items {
		if a.Kind == AdviceChanged {
			return true
		}
	}
	return false
}

// AdviceSummary is one line per item, for a person or an agent's context.
func AdviceSummary(items []AdviceItem) string {
	var b strings.Builder
	for _, a := range items {
		fmt.Fprintf(&b, "  [%s] %s\n", a.ID, a.Reason)
	}
	return b.String()
}
