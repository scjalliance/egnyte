package egnyte

import (
	"context"
	"net/url"
	"strconv"
)

const maxUserPageSize = 100

// ListUsers fetches one page of users. startIndex is 1-based (floored to 1);
// count is clamped to Egnyte's max of 100.
func (c *Client) ListUsers(ctx context.Context, startIndex, count int) (UserList, error) {
	if startIndex < 1 {
		startIndex = 1
	}
	if count < 1 || count > maxUserPageSize {
		count = maxUserPageSize
	}
	q := url.Values{}
	q.Set("startIndex", strconv.Itoa(startIndex))
	q.Set("count", strconv.Itoa(count))
	var list UserList
	if err := c.do(ctx, "GET", "pubapi/v2/users?"+q.Encode(), nil, &list); err != nil {
		return UserList{}, err
	}
	return list, nil
}

// ListAllUsers pages through the whole user directory (active and inactive).
func (c *Client) ListAllUsers(ctx context.Context) ([]User, error) {
	var out []User
	start := 1
	// Termination contract: this loop relies on either a short/empty page or
	// TotalResults being set. A hypothetical server that streamed full pages
	// forever with TotalResults unset would not self-limit here — but real
	// Egnyte always reports totalResults, so this is a documented assumption,
	// not a bug.
	for {
		page, err := c.ListUsers(ctx, start, maxUserPageSize)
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
		if step <= 0 || len(page.Resources) < maxUserPageSize {
			break
		}
		start += step
		if page.TotalResults > 0 && start > page.TotalResults {
			break
		}
	}
	return out, nil
}

// GetUser fetches one user by Egnyte's integer id.
func (c *Client) GetUser(ctx context.Context, id int) (*User, error) {
	var u User
	if err := c.do(ctx, "GET", "pubapi/v2/users/"+strconv.Itoa(id), nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}
