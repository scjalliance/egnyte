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

// scimCoreSchema is the SCIM 1.0 core schema URN Egnyte requires on group writes.
const scimCoreSchema = "urn:scim:schemas:core:1.0"

// groupWriteBody is the SCIM request body for a group create or PATCH. Fields are
// omitted when empty so a rename PATCH carries only displayName and a member
// PATCH carries only members.
type groupWriteBody struct {
	Schemas     []string           `json:"schemas,omitempty"`
	DisplayName string             `json:"displayName,omitempty"`
	Members     []groupWriteMember `json:"members,omitempty"`
}

// groupWriteMember is one member entry in a group write. Operation is empty for an
// add and "delete" for a removal (SCIM 1.0 PATCH member semantics).
type groupWriteMember struct {
	Value     string `json:"value"`
	Operation string `json:"operation,omitempty"`
}

// CreateGroup creates an Egnyte group with the given displayName, with memberIDs
// (Egnyte user ids, decimal strings) inlined so the new group carries its full
// roster in one call. Returns the created group, including its assigned id.
func (c *Client) CreateGroup(ctx context.Context, displayName string, memberIDs []string) (*Group, error) {
	body := groupWriteBody{Schemas: []string{scimCoreSchema}, DisplayName: displayName}
	for _, id := range memberIDs {
		body.Members = append(body.Members, groupWriteMember{Value: id})
	}
	var g Group
	if err := c.do(ctx, "POST", "pubapi/v2/groups", body, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// RenameGroup sets a group's displayName. Membership is untouched.
func (c *Client) RenameGroup(ctx context.Context, id, newDisplayName string) error {
	body := groupWriteBody{Schemas: []string{scimCoreSchema}, DisplayName: newDisplayName}
	return c.do(ctx, "PATCH", "pubapi/v2/groups/"+url.PathEscape(id), body, nil)
}

// PatchGroupMembers adds and/or removes group members by Egnyte user id (decimal
// strings). Adds carry no operation; removals carry operation "delete". An empty
// add+remove pair is a no-op that makes no HTTP call.
func (c *Client) PatchGroupMembers(ctx context.Context, id string, add, remove []string) error {
	if len(add) == 0 && len(remove) == 0 {
		return nil
	}
	body := groupWriteBody{Schemas: []string{scimCoreSchema}}
	for _, m := range add {
		body.Members = append(body.Members, groupWriteMember{Value: m})
	}
	for _, m := range remove {
		body.Members = append(body.Members, groupWriteMember{Value: m, Operation: "delete"})
	}
	return c.do(ctx, "PATCH", "pubapi/v2/groups/"+url.PathEscape(id), body, nil)
}
