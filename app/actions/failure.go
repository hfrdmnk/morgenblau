package actions

import (
	"cmp"
	"errors"
	"net/http"

	"go.laravel.com/web"

	"app/pds"
)

type Failure struct {
	Status  int
	Code    string
	Field   string
	Message string
	cause   error
}

func (f *Failure) Error() string { return f.Message }

func (f *Failure) Unwrap() error { return f.cause }

func (f *Failure) Respond(r *web.Request) *web.Response {
	if r.ExpectsJSON() {
		return web.JSON(map[string]string{"code": cmp.Or(f.Code, "invalid_request"), "message": f.Message}).WithStatus(f.Status)
	}
	return web.Back().WithError(cmp.Or(f.Field, f.Code), f.Message)
}

func invalid(field, message string) *Failure {
	return &Failure{Status: http.StatusBadRequest, Field: field, Message: message}
}

func notFound() *Failure {
	return &Failure{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
}

func upstream(message string) *Failure {
	return &Failure{Status: http.StatusBadGateway, Code: "upstream_error", Message: message}
}

func upstreamAfter(cause error, message string) *Failure {
	failure := upstream(message)
	failure.cause = cause
	return failure
}

func upstreamPDS(cause error) *Failure {
	if errors.Is(cause, pds.ErrStorageCheck) {
		return &Failure{Status: http.StatusBadGateway, Code: "storage_check_failed", Message: "Morgenblau couldn’t reach the service that hosts your account.", cause: cause}
	}
	return upstream(upstreamPDSError)
}

func invalidRecord() *Failure {
	return &Failure{Status: http.StatusInternalServerError, Code: "invalid_record", Message: "internal error"}
}

func reauthRequired() *Failure {
	return &Failure{Status: http.StatusForbidden, Code: "reauth_required", Message: "sign in again to enable ATProto subscriptions"}
}

const siteFollowedAsOtherKind = "Pick either the RSS feed or the ATProto publication for a site, not both"
