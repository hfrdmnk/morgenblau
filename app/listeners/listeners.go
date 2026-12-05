package listeners

import laravel "go.laravel.com"

var All = []laravel.Listener{
	laravel.Listen(SyncOnSignIn),
	laravel.Listen(SyncOnEntry),
	laravel.Listen(SyncOnRequest),
	laravel.ListenQueued(FetchRequestedFeed),
}
