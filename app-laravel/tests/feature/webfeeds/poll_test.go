package webfeeds_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/queuetest"

	"app/commands"
	"app/database/factories"
	"app/jobs"
	"app/models"
)

func followedFeed(t *testing.T) (*laraveltest.Client, *generator, string) {
	t.Helper()
	gen := &generator{generated: exampleGenerated()}
	reader, _ := generateFrom(t, gen, 0)
	id := postSource(reader, url.Values{"url": {"https://news.example.com/"}}).AssertOK().Flash[string]("generated.id")
	feed := reader.Create(factories.Feed, func(f *models.Feed) { f.FeedURL = publicBase + "/feed/" + id })
	reader.Create(factories.Subscription, func(s *models.Subscription) { s.FeedID = feed.ID })
	return reader, gen, id
}

func TestTheWakeQueuesOnePollPerDueFollowedSource(t *testing.T) {
	client, _, id := followedFeed(t)
	queued := queuetest.New(client)

	if err := commands.QueueWebSourcePolls(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertNothingPushed()

	client.Travel(2 * time.Hour)
	if err := commands.QueueWebSourcePolls(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertPushedTimes[jobs.PollWebSource](1)
	queued.AssertPushed(func(job queuetest.Job[jobs.PollWebSource]) bool {
		return job.Job.SourceID == id
	})
}

func TestAnUnfollowedFeedIsPolledOnlyWhileOutsideReadersFetchIt(t *testing.T) {
	gen := &generator{generated: exampleGenerated()}
	client, _ := generateFrom(t, gen, 0)
	id := postSource(client, url.Values{"url": {"https://news.example.com/"}}).AssertOK().Flash[string]("generated.id")
	queued := queuetest.New(client)

	client.Travel(2 * time.Hour)
	if err := commands.QueueWebSourcePolls(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertNothingPushed()

	client.NewBrowser().Get("/feed/" + id).AssertOK()
	if err := commands.QueueWebSourcePolls(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertPushedTimes[jobs.PollWebSource](1)
}

func TestAPollJobPollsItsSourceOncePerDueTime(t *testing.T) {
	client, gen, id := followedFeed(t)
	client.Travel(2 * time.Hour)

	client.Attempt(jobs.PollWebSource{SourceID: id}).AssertSucceeded()
	client.Attempt(jobs.PollWebSource{SourceID: id}).AssertSucceeded()
	if got := gen.pollCount(); got != 1 {
		t.Errorf("polls = %d, want one: the second job found the source no longer due", got)
	}
	src := storedSource(t, client, id)
	if src.LastPolledAt == nil || src.NextPollAt == nil || !src.NextPollAt.After(*src.LastPolledAt) {
		t.Errorf("last polled %v, next poll %v; want the next poll scheduled after this one", src.LastPolledAt, src.NextPollAt)
	}
}

func TestAPollJobForADeletedSourceSucceedsQuietly(t *testing.T) {
	client, gen, _ := followedFeed(t)

	client.Attempt(jobs.PollWebSource{SourceID: "missing"}).AssertSucceeded()
	if got := gen.pollCount(); got != 0 {
		t.Errorf("polls = %d", got)
	}
}

func TestNothingIsQueuedWithoutAGenerator(t *testing.T) {
	client, _, _ := followedFeed(t)
	install(client, nil, 0)
	queued := queuetest.New(client)

	client.Travel(2 * time.Hour)
	if err := commands.QueueWebSourcePolls(client.Context()); err != nil {
		t.Fatal(err)
	}
	queued.AssertNothingPushed()
}

func TestTheWakeSchedulesWebSourcePolls(t *testing.T) {
	client := newClient(t)

	client.Command("schedule:list").AssertSuccessful().AssertOutputContains("web-source-polls")
}
