package egnyte

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Name is an Egnyte user's structured name.
type Name struct {
	GivenName  string `json:"givenName"`
	FamilyName string `json:"familyName"`
	Formatted  string `json:"formatted"`
}

// User is an Egnyte user directory record (identity-relevant fields; other
// audit/metadata fields returned by the API are tolerated but not surfaced).
type User struct {
	ID                int    `json:"id"`
	UserName          string `json:"userName"`
	ExternalID        string `json:"externalId"`
	Email             string `json:"email"`
	Name              Name   `json:"name"`
	Active            bool   `json:"active"`
	Locked            bool   `json:"locked"`
	UserType          string `json:"userType"`
	AuthType          string `json:"authType"`
	IdpUserID         string `json:"idpUserId"`
	UserPrincipalName string `json:"userPrincipalName"`
	IsServiceAccount  bool   `json:"isServiceAccount"`
}

// UserList is the paged envelope returned by GET /pubapi/v2/users.
type UserList struct {
	TotalResults int    `json:"totalResults"`
	ItemsPerPage int    `json:"itemsPerPage"`
	StartIndex   int    `json:"startIndex"`
	Resources    []User `json:"resources"`
}

// GroupMember is a single member entry inside a Group's members list. Value is
// the member's Egnyte user id (SCIM 1.0 "members":[{"value":...}] shape),
// normalized to its decimal-string form.
type GroupMember struct {
	Value string `json:"value"`
}

// UnmarshalJSON accepts the SCIM member "value" as either a JSON string or a
// JSON number. Egnyte returns the numeric user id (matching User.ID), while the
// SCIM spec nominally types it as a string; tolerate both and normalize to the
// decimal-string form (== strconv.Itoa(User.ID), the join key consumers rely
// on). A JSON null (or absent value) yields the empty string.
func (m *GroupMember) UnmarshalJSON(data []byte) error {
	var raw struct {
		Value any `json:"value"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.Value.(type) {
	case string:
		m.Value = v
	case float64:
		m.Value = strconv.FormatInt(int64(v), 10)
	case nil:
		m.Value = ""
	default:
		return fmt.Errorf("egnyte: unexpected group member value type %T", v)
	}
	return nil
}

// Group is an Egnyte SCIM 1.0 group record (identity-relevant fields; other
// audit/metadata fields returned by the API are tolerated but not surfaced).
type Group struct {
	ID          string        `json:"id"`
	DisplayName string        `json:"displayName"`
	Members     []GroupMember `json:"members"`
}

// GroupList is the paged envelope returned by GET /pubapi/v2/groups. It mirrors
// UserList's SCIM envelope tags.
type GroupList struct {
	TotalResults int     `json:"totalResults"`
	ItemsPerPage int     `json:"itemsPerPage"`
	StartIndex   int     `json:"startIndex"`
	Resources    []Group `json:"resources"`
}
