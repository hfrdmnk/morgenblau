package access

import (
	"testing"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

func TestParseAllowlist(t *testing.T) {
	for _, tc := range []struct {
		name, dids string
		wantError  bool
	}{
		{name: "multiple trimmed DIDs", dids: " did:plc:allowed , did:web:reader.example.com , did:plc:allowed "},
		{name: "empty list", wantError: true},
		{name: "whitespace list", dids: "  ", wantError: true},
		{name: "handle instead of DID", dids: "reader.example", wantError: true},
		{name: "invalid second entry", dids: "did:plc:allowed,reader.example", wantError: true},
		{name: "trailing comma", dids: "did:plc:allowed,", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed, err := ParseAllowlist(tc.dids)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, wantError = %v", err, tc.wantError)
			}
			if err != nil {
				return
			}
			if !allowed.Allows("did:plc:allowed") || !allowed.Allows("did:web:reader.example.com") {
				t.Fatal("expected listed accounts to be admitted")
			}
			for _, did := range []syntax.DID{"did:plc:other", "did:plc:allowedmore", "did:web:other.example.com"} {
				if allowed.Allows(did) {
					t.Fatalf("Allows(%q) = true, want unlisted account refused", did)
				}
			}
		})
	}
}

func TestANilAllowlistAdmitsEveryone(t *testing.T) {
	var open Allowlist
	if !open.Allows("did:plc:anyone") {
		t.Fatal("a nil allowlist is alpha mode off and must admit everyone")
	}
	if (Allowlist{}).Allows("did:plc:anyone") {
		t.Fatal("an empty allowlist must admit nobody")
	}
}

func TestParseAdmins(t *testing.T) {
	for _, tc := range []struct {
		name, dids string
		wantError  bool
		want       []syntax.DID
	}{
		{name: "unset admits nobody"},
		{name: "whitespace admits nobody", dids: "  "},
		{name: "multiple trimmed DIDs", dids: " did:plc:admin , did:web:operator.example.com ", want: []syntax.DID{"did:plc:admin", "did:web:operator.example.com"}},
		{name: "handle instead of DID", dids: "operator.example", wantError: true},
		{name: "invalid second entry", dids: "did:plc:admin,operator.example", wantError: true},
		{name: "trailing comma", dids: "did:plc:admin,", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admins, err := ParseAdmins(tc.dids)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, wantError = %v", err, tc.wantError)
			}
			if err != nil {
				return
			}
			for _, did := range tc.want {
				if !admins.Includes(did) {
					t.Errorf("Includes(%q) = false, want listed admin admitted", did)
				}
			}
			for _, did := range []syntax.DID{"did:plc:reader", "did:plc:adminmore", "did:web:other.example.com"} {
				if admins.Includes(did) {
					t.Errorf("Includes(%q) = true, want unlisted account refused", did)
				}
			}
		})
	}
}
