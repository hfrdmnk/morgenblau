package lexicon

const (
	Subscription = "blue.morgen.feed.subscription"
	Save         = "blue.morgen.feed.save"
	Share        = "blue.morgen.feed.share"
	Follow       = "blue.morgen.graph.follow"
	Personal     = "blue.morgen.personal"
)

const (
	SourceRSS      = Subscription + "#rssFeed"
	SourceStandard = Subscription + "#standardPublication"
)
