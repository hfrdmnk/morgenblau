package scopes

import (
	"slices"

	"app/atsession"
)

const StandardSubscription = "repo:site.standard.graph.subscription"

func HasStandardSubscriptionWrite(sess *atsession.Session) bool {
	if sess == nil || sess.Data == nil {
		return false
	}
	if sess.IsPassword() {
		return true
	}
	return slices.Contains(sess.Data.Scopes, StandardSubscription)
}
