package tests

import (
	"io"
	"net/http"
	"strings"

	"go.laravel.com/laraveltest"

	"app/fetcher"
	"app/services"
)

type feedTransport map[string]bool

func (served feedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !served[r.URL.String()] {
		return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
	}
	body := `<rss version="2.0"><channel><title>Example Publication</title><link>https://feeds.example.com/</link></channel></rss>`
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func ServeFeeds(client *laraveltest.Client, feedURLs ...string) {
	served := feedTransport{}
	for _, u := range feedURLs {
		served[u] = true
	}
	services.From(client.Context()).Fetcher = fetcher.New(fetcher.WithTransport(served))
}
