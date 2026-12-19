package lexicon

const (
	Subscription = "blue.morgen.feed.subscription"
	Save         = "blue.morgen.feed.save"
	Collection   = "blue.morgen.feed.collection"
	Share        = "blue.morgen.feed.share"
	Follow       = "blue.morgen.graph.follow"
	Personal     = "blue.morgen.personal"
)

const OwnCollection = "self"

const (
	SourceRSS      = Subscription + "#rssFeed"
	SourceStandard = Subscription + "#standardPublication"
)
