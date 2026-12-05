package reading_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"app/actions"
	"app/safehttp"
	"app/services"
	"app/tests"
)

func TestTheSharedHTTPClientRefusesLoopbackAndPrivateAddresses(t *testing.T) {
	client := tests.New(t)
	var reached atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
	}))
	t.Cleanup(server.Close)

	for _, target := range []string{server.URL + "/icon.png", "http://10.0.0.1/icon.png"} {
		resp, err := actions.GetImage(client.Context(), services.From(client.Context()).SafeHTTP(), target)
		if err == nil {
			resp.Body.Close()
		}
		if !errors.Is(err, safehttp.ErrBlockedAddress) {
			t.Errorf("GetImage(%s) err = %v, want ErrBlockedAddress", target, err)
		}
	}
	if reached.Load() {
		t.Error("the loopback server was reached")
	}
}
