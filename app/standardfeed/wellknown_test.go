package standardfeed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/atxrpc"
)

func TestFetchWellKnown(t *testing.T) {
	pubURI := "at://did:plc:pub123/site.standard.publication/3abc"
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"hit", http.StatusOK, pubURI, pubURI},
		{"hit with whitespace", http.StatusOK, "  " + pubURI + "\n", pubURI},
		{"404 miss", http.StatusNotFound, "not found", ""},
		{"html garbage", http.StatusOK, "<!doctype html><html></html>", ""},
		{"wrong collection", http.StatusOK, "at://did:plc:pub123/app.bsky.feed.post/3abc", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotUA string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotUA = r.Header.Get("User-Agent")
				w.WriteHeader(tc.status)
				if _, err := w.Write([]byte(tc.body)); err != nil {
					t.Error(err)
				}
			}))
			defer srv.Close()

			client := NewClient(&fakeResolver{}, srv.Client(), &atxrpc.HostCooldown{})
			got, err := client.FetchWellKnown(context.Background(), srv.URL+"/some/article")
			if err != nil {
				t.Fatalf("FetchWellKnown: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if gotPath != "/.well-known/site.standard.publication" {
				t.Fatalf("probe path = %q", gotPath)
			}
			if !strings.Contains(gotUA, "Morgenblau") {
				t.Errorf("User-Agent = %q, want it to contain Morgenblau", gotUA)
			}
		})
	}
}

func TestFetchWellKnown_UnparsableURL(t *testing.T) {
	client := NewClient(&fakeResolver{}, &http.Client{}, &atxrpc.HostCooldown{})
	got, err := client.FetchWellKnown(context.Background(), "://not-a-url")
	if err != nil || got != "" {
		t.Fatalf("got (%q, %v), want empty miss", got, err)
	}
}
