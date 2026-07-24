package egnyte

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
// the member's Egnyte user id (SCIM 1.0 "members":[{"value":...}] shape).
type GroupMember struct {
	Value string `json:"value"`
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
