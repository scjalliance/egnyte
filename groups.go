package egnyte

import (
	"context"
	"net/url"
	"strconv"
)

const maxGroupPageSize = 100

// ListGroups fetches one page of SCIM groups. startIndex is 1-based (floored to
// 1); count is clamped to Egnyte's max of 100.
func (c *Client) ListGroups(ctx context.Context, startIndex, count int) (GroupList, error) {
	if startIndex < 1 {
		startIndex = 1
	}
	if count < 1 || count > maxGroupPageSize {
		count = maxGroupPageSize
	}
	q := url.Values{}
	q.Set("startIndex", strconv.Itoa(startIndex))
	q.Set("count", strconv.Itoa(count))
	var list GroupList
	if err := c.do(ctx, "GET", "pubapi/v2/groups?"+q.Encode(), nil, &list); err != nil {
		return GroupList{}, err
	}
	return list, nil
}

// ListAllGroups pages through the whole group directory to exhaustion. Unlike
// the legacy Make integration, it applies no page cap: it stops only on a
// short/empty page or once past the server-reported total.
func (c *Client) ListAllGroups(ctx context.Context) ([]Group, error) {
	var out []Group
	start := 1
	// Termination contract: this loop relies on either a short/empty page or
	// TotalResults being set. A hypothetical server that streamed full pages
	// forever with TotalResults unset would not self-limit here — but real
	// Egnyte always reports totalResults, so this is a documented assumption,
	// not a bug.
	for {
		page, err := c.ListGroups(ctx, start, maxGroupPageSize)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Resources...)
		// Advance by the server-reported page size; fall back to len(resources).
		step := page.ItemsPerPage
		if step <= 0 {
			step = len(page.Resources)
		}
		// Terminate on a short/empty page or once past the total (guards against
		// a zero-step infinite loop).
		if step <= 0 || len(page.Resources) < maxGroupPageSize {
			break
		}
		start += step
		if page.TotalResults > 0 && start > page.TotalResults {
			break
		}
	}
	return out, nil
}

// GetGroup fetches one group by its Egnyte group id, with members inlined.
func (c *Client) GetGroup(ctx context.Context, id string) (*Group, error) {
	var g Group
	if err := c.do(ctx, "GET", "pubapi/v2/groups/"+url.PathEscape(id), nil, &g); err != nil {
		return nil, err
	}
	return &g, nil
}
