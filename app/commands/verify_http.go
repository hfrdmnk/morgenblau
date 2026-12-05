package commands

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type cookieJar struct {
	path    string
	cookies map[string]string
}

func openJar(path string) (*cookieJar, error) {
	jar := &cookieJar{path: path, cookies: map[string]string{}}
	if path == "" {
		return jar, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return jar, nil
	}
	if err != nil {
		return nil, err
	}
	return jar, json.Unmarshal(raw, &jar.cookies)
}

func (j *cookieJar) save() error {
	if j.path == "" {
		return nil
	}
	return writePrivateJSON(j.path, j.cookies)
}

func (j *cookieJar) keep(res *http.Response) {
	for _, cookie := range res.Cookies() {
		if cookie.MaxAge < 0 || cookie.Value == "" || !cookie.Expires.IsZero() && cookie.Expires.Before(time.Now()) {
			delete(j.cookies, cookie.Name)
			continue
		}
		j.cookies[cookie.Name] = cookie.Value
	}
}

func (j *cookieJar) attach(req *http.Request) {
	for name, value := range j.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
}

var noRedirects = &http.Client{
	Timeout:       2 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type reply struct {
	status  int
	header  http.Header
	body    []byte
	url     string
	hops    []string
	request *http.Request
}

func (j *cookieJar) send(ctx context.Context, method, target string, header http.Header, body []byte) (reply, error) {
	var hops []string
	for range 10 {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return reply{}, err
		}
		for name, values := range header {
			req.Header[name] = values
		}
		j.attach(req)
		res, err := noRedirects.Do(req)
		if err != nil {
			return reply{}, err
		}
		content, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			return reply{}, err
		}
		j.keep(res)
		location := res.Header.Get("Location")
		if res.StatusCode < 300 || res.StatusCode >= 400 || location == "" {
			return reply{status: res.StatusCode, header: res.Header, body: content, url: target, hops: hops, request: req}, nil
		}
		next, err := req.URL.Parse(location)
		if err != nil {
			return reply{}, err
		}
		hops = append(hops, fmt.Sprintf("%d %s", res.StatusCode, next.RequestURI()))
		target = next.String()
		if res.StatusCode == http.StatusSeeOther || method == http.MethodPost && res.StatusCode <= http.StatusFound {
			method, body = http.MethodGet, nil
			header = header.Clone()
			header.Del("Content-Type")
		}
	}
	return reply{}, errors.New("stopped after 10 redirects")
}

var pageScript = regexp.MustCompile(`(?s)<script data-page="[^"]*" type="application/json">(.*?)</script>`)

type inertiaPageObject struct {
	Component     string              `json:"component"`
	Props         map[string]any      `json:"props"`
	URL           string              `json:"url"`
	Version       string              `json:"version"`
	DeferredProps map[string][]string `json:"deferredProps"`
}

func inertiaPage(html []byte) (inertiaPageObject, error) {
	match := pageScript.FindSubmatch(html)
	if match == nil {
		return inertiaPageObject{}, errors.New("the response is not an Inertia page")
	}
	var page inertiaPageObject
	if err := json.Unmarshal(match[1], &page); err != nil {
		return inertiaPageObject{}, fmt.Errorf("read the Inertia page: %w", err)
	}
	if page.Component == "" {
		return inertiaPageObject{}, errors.New("the Inertia page names no component")
	}
	return page, nil
}

func inertiaVersion(html []byte) (string, error) {
	page, err := inertiaPage(html)
	return page.Version, err
}

type visitResult struct {
	status   int
	body     []byte
	page     string
	redirect []string
}

func visit(ctx context.Context, jar *cookieJar, base, lastPage, method, path string, data []byte, only []string) (visitResult, error) {
	origin := path
	if method != http.MethodGet {
		origin = lastPage
	}
	document, err := jar.send(ctx, http.MethodGet, base+origin, http.Header{"Accept": {"text/html,application/xhtml+xml"}}, nil)
	if err != nil {
		return visitResult{}, err
	}
	version, err := inertiaVersion(document.body)
	if err != nil {
		if method == http.MethodGet {
			return visitResult{status: document.status, body: document.body, redirect: document.hops}, nil
		}
		return visitResult{}, fmt.Errorf("GET %s did not render an Inertia page to read the version from (status %d)", origin, document.status)
	}
	header := http.Header{
		"X-Inertia":         {"true"},
		"X-Inertia-Version": {version},
		"X-Requested-With":  {"XMLHttpRequest"},
		"Accept":            {"text/html, application/xhtml+xml"},
		"Referer":           {document.url},
	}
	if method != http.MethodGet {
		if token, ok := jar.cookies["XSRF-TOKEN"]; ok {
			decoded, err := url.QueryUnescape(token)
			if err != nil {
				return visitResult{}, err
			}
			header.Set("X-XSRF-TOKEN", decoded)
		}
		if data != nil {
			header.Set("Content-Type", "application/json")
		}
	}
	answer, err := jar.send(ctx, method, base+path, header, data)
	if err != nil {
		return visitResult{}, err
	}
	result := visitResult{status: answer.status, body: answer.body, redirect: answer.hops}
	if location := answer.header.Get("X-Inertia-Location"); location != "" && len(answer.body) == 0 {
		result.body, err = json.Marshal(map[string]string{"location": location})
		return result, err
	}
	if answer.header.Get("X-Inertia") != "true" {
		return result, nil
	}
	var page map[string]any
	if err := json.Unmarshal(answer.body, &page); err != nil {
		return result, nil
	}
	if err := loadDeferred(ctx, jar, base, header, page); err != nil {
		return result, err
	}
	if len(only) > 0 {
		if err := loadPartial(ctx, jar, base, header, page, only); err != nil {
			return result, err
		}
	}
	result.page, _ = page["url"].(string)
	result.body, err = json.Marshal(page, json.Deterministic(true))
	return result, err
}

func loadDeferred(ctx context.Context, jar *cookieJar, base string, header http.Header, page map[string]any) error {
	groups, _ := page["deferredProps"].(map[string]any)
	if len(groups) == 0 {
		return nil
	}
	for _, names := range groups {
		list, _ := names.([]any)
		var wanted []string
		for _, name := range list {
			if s, ok := name.(string); ok {
				wanted = append(wanted, s)
			}
		}
		if err := loadPartial(ctx, jar, base, header, page, wanted); err != nil {
			return err
		}
	}
	delete(page, "deferredProps")
	return nil
}

func loadPartial(ctx context.Context, jar *cookieJar, base string, header http.Header, page map[string]any, wanted []string) error {
	component, _ := page["component"].(string)
	pageURL, _ := page["url"].(string)
	props, _ := page["props"].(map[string]any)
	if props == nil {
		return nil
	}
	partial := header.Clone()
	partial.Del("Content-Type")
	partial.Del("X-XSRF-TOKEN")
	partial.Set("X-Inertia-Partial-Component", component)
	partial.Set("X-Inertia-Partial-Data", strings.Join(wanted, ","))
	answer, err := jar.send(ctx, http.MethodGet, base+pageURL, partial, nil)
	if err != nil {
		return err
	}
	var loaded struct {
		Props map[string]any `json:"props"`
	}
	if answer.status != http.StatusOK || json.Unmarshal(answer.body, &loaded) != nil {
		return fmt.Errorf("loading the props %s answered %d", strings.Join(wanted, ","), answer.status)
	}
	for _, name := range wanted {
		if value, ok := loaded.Props[name]; ok {
			props[name] = value
		}
	}
	return nil
}
