package tests

import (
	"bytes"
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func InertiaJSON(t testing.TB, client *laraveltest.Client, method, path string, body any) *webtest.Response {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/html, application/xhtml+xml")
	request.Header.Set("X-Inertia", "true")
	return client.Do(request)
}

func AssetVersion(client *laraveltest.Client, page string) string {
	return client.WithoutRedirects().WithHeader("X-Inertia", "true").Get(page).Header.Get("X-Inertia-Version")
}

func SessionErrors(res *webtest.Response) map[string][]string {
	if res.Request == nil || !res.Request.HasSession() {
		return map[string][]string{}
	}
	return maps.Collect(res.Request.Session().Errors("default").All())
}

func AssertRedirectedBack(t testing.TB, res *webtest.Response) {
	t.Helper()
	if res.Status != http.StatusSeeOther && res.Status != http.StatusFound {
		t.Fatalf("status = %d, want a redirect back; body = %s", res.Status, res.Body)
	}
}

func AssertRedirectedBackWithError(t testing.TB, res *webtest.Response, field, message string) {
	t.Helper()
	AssertRedirectedBack(t, res)
	if got := SessionErrors(res)[field]; len(got) == 0 || message != "" && got[0] != message {
		t.Fatalf("errors = %v, want %s: %q", SessionErrors(res), field, message)
	}
}

func AssertRedirectedBackWithoutErrors(t testing.TB, res *webtest.Response) {
	t.Helper()
	AssertRedirectedBack(t, res)
	res.AssertValid()
}
