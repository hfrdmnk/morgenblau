package jobs

import "app/newsletters"

var All = []any{
	SyncReader{},
	PollWebSource{},
	newsletters.ProcessReceipt{},
}
