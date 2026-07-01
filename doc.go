// Package egnyte is a generic, policy-free Go client for the Egnyte Public API.
//
// It provides OAuth2 (resource-owner password grant) authentication, transport,
// typed errors, retry/backoff, and pagination, plus read access to the user
// directory. It carries no organization-specific knowledge: callers name the
// fields they want and interpret the values themselves.
package egnyte
