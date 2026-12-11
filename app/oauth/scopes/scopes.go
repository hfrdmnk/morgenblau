package scopes

import (
	"maps"
	"slices"

	"app/atsession"
)

const StandardSubscription = "repo:site.standard.graph.subscription"

type ImportList struct {
	Name       string
	Collection string
	SpaceType  string
}

func (l ImportList) ReadScope() string {
	return "space:" + l.SpaceType + "?skey=self&collection=" + l.Collection + "&action=read"
}

var ImportLists = map[string]ImportList{
	"skyreader": {Name: "Skyreader", Collection: "app.skyreader.feed.subscription", SpaceType: "app.skyreader.space.subscriptions"},
	"glean":     {Name: "Glean", Collection: "at.glean.subscription", SpaceType: "at.glean.personal"},
}

func Declared(signIn []string) []string {
	declared := slices.Clone(signIn)
	for _, provider := range slices.Sorted(maps.Keys(ImportLists)) {
		declared = append(declared, ImportLists[provider].ReadScope())
	}
	return declared
}

func HasStandardSubscriptionWrite(sess *atsession.Session) bool {
	if sess == nil || sess.Data == nil {
		return false
	}
	if sess.IsPassword() {
		return true
	}
	return slices.Contains(sess.Data.Scopes, StandardSubscription)
}
