package readers

import (
	"net/url"
	"strings"

	"go.laravel.com/web"
)

const landingKey = "landing_path"

func RememberLanding(r *web.Request, path string) {
	if !localPath(path) {
		r.Session().Forget(landingKey)
		return
	}
	r.Session().Put(landingKey, path)
}

func Landing(r *web.Request) string {
	path, _ := r.Session().Pull[string](landingKey)
	if !localPath(path) {
		return "/"
	}
	return path
}

func localPath(path string) bool {
	parsed, err := url.Parse(path)
	return err == nil && parsed.Scheme == "" && parsed.Host == "" &&
		strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.Contains(path, `\`)
}
