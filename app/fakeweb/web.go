package fakeweb

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

type document struct{ contentType, body string }

type web map[string]document

func (s Site) Client() *http.Client { return &http.Client{Transport: s.pages()} }

func (w web) put(rawURL, contentType, body string) {
	w[strings.TrimPrefix(rawURL, "https://")] = document{contentType, body}
}

func (w web) RoundTrip(r *http.Request) (*http.Response, error) {
	canonical, ok := w.canonical(r.URL)
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: r.URL.Host, IsNotFound: true}
	}
	doc, found := w[canonical.Host+canonical.Path]
	switch {
	case !found:
		return respond(r, http.StatusNotFound, http.Header{"Content-Type": {"text/html"}}, "<html><body><h1>Not found</h1></body></html>"), nil
	case canonical.String() != r.URL.String():
		return respond(r, http.StatusMovedPermanently, http.Header{"Location": {canonical.String()}}, ""), nil
	}
	return respond(r, http.StatusOK, http.Header{"Content-Type": {doc.contentType}}, doc.body), nil
}

func (w web) canonical(u *url.URL) (*url.URL, bool) {
	c := *u
	c.Scheme = "https"
	if c.Path == "" {
		c.Path = "/"
	}
	if !w.serves(c.Host) {
		if c.Host = strings.TrimPrefix(c.Host, "www."); c.Host == u.Host {
			c.Host = "www." + u.Host
		}
		if !w.serves(c.Host) {
			return nil, false
		}
	}
	if _, ok := w[c.Host+c.Path]; ok {
		return &c, true
	}
	flipped := strings.TrimSuffix(c.Path, "/")
	if flipped == c.Path {
		flipped += "/"
	}
	if _, ok := w[c.Host+flipped]; ok {
		c.Path = flipped
	}
	return &c, true
}

func (w web) serves(host string) bool {
	_, ok := w[host+"/"]
	return ok
}

func respond(r *http.Request, status int, header http.Header, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: header, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r,
	}
}
