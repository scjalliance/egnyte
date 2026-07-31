package egnyte

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestGetGroup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pubapi/v2/groups/grp-1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":"grp-1","displayName":"engineering",
			"members":[{"value":"11"},{"value":"22"}]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	g, err := c.GetGroup(context.Background(), "grp-1")
	if err != nil {
		t.Fatalf("GetGroup: %v", err)
	}
	if g.ID != "grp-1" || g.DisplayName != "engineering" {
		t.Fatalf("group = %+v", g)
	}
	if len(g.Members) != 2 || g.Members[0].Value != "11" || g.Members[1].Value != "22" {
		t.Fatalf("members = %+v", g.Members)
	}
}

// TestGetGroupNumericMemberValue covers the real Egnyte response shape: the
// SCIM member "value" comes back as a JSON NUMBER (the user id), not a string.
// The decoder must normalize it to the decimal-string form so it joins against
// strconv.Itoa(User.ID). Mixed number/string/null members are all tolerated.
func TestGetGroupNumericMemberValue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"grp-9","displayName":"projects",
			"members":[{"value":11},{"value":"22"},{"value":103823},{"value":null}]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	g, err := c.GetGroup(context.Background(), "grp-9")
	if err != nil {
		t.Fatalf("GetGroup: %v", err)
	}
	want := []string{"11", "22", "103823", ""}
	if len(g.Members) != len(want) {
		t.Fatalf("members = %+v", g.Members)
	}
	for i, w := range want {
		if g.Members[i].Value != w {
			t.Errorf("member[%d].Value = %q, want %q", i, g.Members[i].Value, w)
		}
	}
}

func TestListGroupsClampsParams(t *testing.T) {
	var gotStart, gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStart = r.URL.Query().Get("startIndex")
		gotCount = r.URL.Query().Get("count")
		w.Write([]byte(`{"totalResults":0,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	if _, err := c.ListGroups(context.Background(), 0, 500); err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	if gotStart != "1" {
		t.Fatalf("startIndex = %q, want 1 (floored)", gotStart)
	}
	if gotCount != "100" {
		t.Fatalf("count = %q, want 100 (clamped)", gotCount)
	}
}

// TestListAllGroupsPaginates is the paging-to-exhaustion regression: two full
// pages must be concatenated (the legacy Make integration capped at 500).
func TestListAllGroupsPaginates(t *testing.T) {
	const total = 250 // > 2 full pages, and well past the old 500-item Make cap boundary in shape
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, _ := strconv.Atoi(r.URL.Query().Get("startIndex"))
		count, _ := strconv.Atoi(r.URL.Query().Get("count"))
		if start < 1 {
			start = 1
		}
		var buf string
		n := 0
		for i := start; i < start+count && i <= total; i++ {
			if n > 0 {
				buf += ","
			}
			buf += fmt.Sprintf(`{"id":"g%d","displayName":"grp%d","members":[{"value":"%d"}]}`, i, i, i)
			n++
		}
		w.Write([]byte(fmt.Sprintf(`{"totalResults":%d,"itemsPerPage":%d,"startIndex":%d,"resources":[%s]}`, total, n, start, buf)))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	groups, err := c.ListAllGroups(context.Background())
	if err != nil {
		t.Fatalf("ListAllGroups: %v", err)
	}
	if len(groups) != total {
		t.Fatalf("len = %d, want %d", len(groups), total)
	}
	if groups[0].ID != "g1" || groups[total-1].ID != fmt.Sprintf("g%d", total) {
		t.Fatalf("first/last = %s/%s", groups[0].ID, groups[total-1].ID)
	}
	// Members must decode along the way.
	if len(groups[0].Members) != 1 || groups[0].Members[0].Value != "1" {
		t.Fatalf("group[0] members = %+v", groups[0].Members)
	}
}

// TestListAllGroupsConcatenatesTwoPages exercises the two-page boundary directly:
// exactly 100 + 40 groups over two requests, concatenated in order.
func TestListAllGroupsConcatenatesTwoPages(t *testing.T) {
	const total = 140
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		start, _ := strconv.Atoi(r.URL.Query().Get("startIndex"))
		if start < 1 {
			start = 1
		}
		var buf string
		n := 0
		for i := start; i < start+maxGroupPageSize && i <= total; i++ {
			if n > 0 {
				buf += ","
			}
			buf += fmt.Sprintf(`{"id":"g%d","displayName":"grp%d"}`, i, i)
			n++
		}
		w.Write([]byte(fmt.Sprintf(`{"totalResults":%d,"itemsPerPage":%d,"startIndex":%d,"resources":[%s]}`, total, n, start, buf)))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	groups, err := c.ListAllGroups(context.Background())
	if err != nil {
		t.Fatalf("ListAllGroups: %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2 (100 + 40)", requests)
	}
	if len(groups) != total {
		t.Fatalf("len = %d, want %d", len(groups), total)
	}
	if groups[0].ID != "g1" || groups[total-1].ID != "g140" {
		t.Fatalf("first/last = %s/%s", groups[0].ID, groups[total-1].ID)
	}
}

func TestListAllGroupsZeroItemsPerPageTerminates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pathological: claims 10 total but returns an empty page with itemsPerPage 0.
		w.Write([]byte(`{"totalResults":10,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	groups, err := c.ListAllGroups(context.Background())
	if err != nil {
		t.Fatalf("ListAllGroups: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("len = %d, want 0 (must terminate, not loop)", len(groups))
	}
}

// TestGetGroup401IsHardError confirms the shared transport surfaces a 401 as a
// hard *APIError on the group read path (no silent retry), same as users.
func TestGetGroup401IsHardError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := testClient(t, srv)
	_, err := c.GetGroup(context.Background(), "grp-1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("err = %v, want *APIError 401", err)
	}
}

func TestCreateGroup(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Write([]byte(`{"id":"grp-new","displayName":"projects","members":[{"value":11}]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)

	g, err := c.CreateGroup(context.Background(), "projects", []string{"11", "22"})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if gotMethod != "POST" || gotPath != "/pubapi/v2/groups" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["displayName"] != "projects" {
		t.Errorf("displayName = %v", gotBody["displayName"])
	}
	schemas, _ := gotBody["schemas"].([]any)
	if len(schemas) != 1 || schemas[0] != "urn:scim:schemas:core:1.0" {
		t.Errorf("schemas = %v", gotBody["schemas"])
	}
	members, _ := gotBody["members"].([]any)
	if len(members) != 2 {
		t.Fatalf("members = %v", gotBody["members"])
	}
	first, _ := members[0].(map[string]any)
	if first["value"] != "11" {
		t.Errorf("members[0].value = %v", first["value"])
	}
	if g.ID != "grp-new" {
		t.Errorf("returned group id = %q", g.ID)
	}
}

func TestCreateGroupNoMembersOmitsEmptyList(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"id":"grp-empty","displayName":"empty-role"}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)

	g, err := c.CreateGroup(context.Background(), "empty-role", nil)
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if g.ID != "grp-empty" {
		t.Errorf("id = %q", g.ID)
	}
	if members, ok := gotBody["members"]; ok {
		if ms, _ := members.([]any); len(ms) != 0 {
			t.Errorf("members should be absent or empty, got %v", members)
		}
	}
}

func TestRenameGroup(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := testClient(t, srv)

	if err := c.RenameGroup(context.Background(), "grp-1", "new-name"); err != nil {
		t.Fatalf("RenameGroup: %v", err)
	}
	if gotMethod != "PATCH" || gotPath != "/pubapi/v2/groups/grp-1" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotBody["displayName"] != "new-name" {
		t.Errorf("displayName = %v", gotBody["displayName"])
	}
}

func TestPatchGroupMembersAddAndRemove(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := testClient(t, srv)

	if err := c.PatchGroupMembers(context.Background(), "grp-2", []string{"11"}, []string{"22"}); err != nil {
		t.Fatalf("PatchGroupMembers: %v", err)
	}
	if gotMethod != "PATCH" || gotPath != "/pubapi/v2/groups/grp-2" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	members, _ := gotBody["members"].([]any)
	if len(members) != 2 {
		t.Fatalf("members = %v", gotBody["members"])
	}
	add, _ := members[0].(map[string]any)
	if add["value"] != "11" {
		t.Errorf("add value = %v", add["value"])
	}
	if _, hasOp := add["operation"]; hasOp {
		t.Errorf("add member must NOT carry an operation key, got %v", add)
	}
	del, _ := members[1].(map[string]any)
	if del["value"] != "22" || del["operation"] != "delete" {
		t.Errorf("remove member = %v, want value 22 + operation delete", del)
	}
}

func TestPatchGroupMembersNoOpMakesNoRequest(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := testClient(t, srv)

	if err := c.PatchGroupMembers(context.Background(), "grp-3", nil, nil); err != nil {
		t.Fatalf("PatchGroupMembers: %v", err)
	}
	if calls != 0 {
		t.Errorf("expected no HTTP call for an empty patch, got %d", calls)
	}
}
