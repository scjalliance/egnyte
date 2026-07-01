package egnyte

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestGetUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pubapi/v2/users/42" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":42,"userName":"jdoe","email":"j@acme.com","externalId":"S-1-5-21",
			"name":{"givenName":"Jane","familyName":"Doe","formatted":"Jane Doe"},
			"active":true,"userType":"power","authType":"ad"}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	u, err := c.GetUser(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.ID != 42 || u.Email != "j@acme.com" || u.ExternalID != "S-1-5-21" {
		t.Fatalf("user = %+v", u)
	}
	if u.Name.GivenName != "Jane" || u.Name.Formatted != "Jane Doe" || !u.Active || u.UserType != "power" {
		t.Fatalf("user fields = %+v", u)
	}
}

func TestListUsersClampsParams(t *testing.T) {
	var gotStart, gotCount string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotStart = r.URL.Query().Get("startIndex")
		gotCount = r.URL.Query().Get("count")
		w.Write([]byte(`{"totalResults":0,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	if _, err := c.ListUsers(context.Background(), 0, 500); err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if gotStart != "1" {
		t.Fatalf("startIndex = %q, want 1 (floored)", gotStart)
	}
	if gotCount != "100" {
		t.Fatalf("count = %q, want 100 (clamped)", gotCount)
	}
}

func TestListAllUsersPaginates(t *testing.T) {
	const total = 250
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
			buf += fmt.Sprintf(`{"id":%d,"email":"u%d@acme.com","active":true}`, i, i)
			n++
		}
		w.Write([]byte(fmt.Sprintf(`{"totalResults":%d,"itemsPerPage":%d,"startIndex":%d,"resources":[%s]}`, total, n, start, buf)))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	users, err := c.ListAllUsers(context.Background())
	if err != nil {
		t.Fatalf("ListAllUsers: %v", err)
	}
	if len(users) != total {
		t.Fatalf("len = %d, want %d", len(users), total)
	}
	if users[0].ID != 1 || users[total-1].ID != total {
		t.Fatalf("first/last = %d/%d", users[0].ID, users[total-1].ID)
	}
}

func TestListAllUsersZeroItemsPerPageTerminates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Pathological: claims 10 total but returns an empty page with itemsPerPage 0.
		w.Write([]byte(`{"totalResults":10,"itemsPerPage":0,"startIndex":1,"resources":[]}`))
	}))
	defer srv.Close()
	c := testClient(t, srv)
	users, err := c.ListAllUsers(context.Background())
	if err != nil {
		t.Fatalf("ListAllUsers: %v", err)
	}
	if len(users) != 0 {
		t.Fatalf("len = %d, want 0 (must terminate, not loop)", len(users))
	}
}
