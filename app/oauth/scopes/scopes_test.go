package scopes

import (
	"testing"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/syntax"

	"app/atsession"
)

func sessionWith(scopes []string) *atsession.Session {
	return &atsession.Session{Data: &atsession.Data{Scopes: scopes}}
}

func TestHasStandardSubscriptionWrite(t *testing.T) {
	did := syntax.DID("did:plc:abcdefghijklmnopqrstuvwx")
	password := atsession.NewPassword(&atclient.APIClient{AccountDID: &did, Auth: &atclient.PasswordAuth{}}, "dev-example")
	cases := []struct {
		name string
		sess *atsession.Session
		want bool
	}{
		{"subscription grant", sessionWith([]string{"atproto", "include:blue.morgen.access", StandardSubscription}), true},
		{"unrelated repo grant", sessionWith([]string{"atproto", "repo:site.standard.graph.recommend"}), false},
		{"grant from before the scope was requested, which a refresh never widens", sessionWith([]string{"atproto", "include:blue.morgen.access"}), false},
		{"nil scopes", sessionWith(nil), false},
		{"empty string elements", sessionWith([]string{"", ""}), false},
		{"nil session", nil, false},
		{"nil data", &atsession.Session{}, false},
		{"password session, whose authority the PDS enforces instead of OAuth scopes", password, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasStandardSubscriptionWrite(tc.sess); got != tc.want {
				t.Fatalf("HasStandardSubscriptionWrite = %v, want %v", got, tc.want)
			}
		})
	}
}
