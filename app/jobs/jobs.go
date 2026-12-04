package jobs

import "app/newsletters"

var All = []any{
	SyncReader{},
	FetchFeed{},
	PollWebSource{},
	newsletters.ProcessReceipt{},
}
