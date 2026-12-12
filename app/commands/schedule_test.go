package commands

import (
	"context"
	"testing"

	"go.laravel.com/schedule"
)

func TestEveryScheduledTaskRunsOnTheWakeTickOnOneRunner(t *testing.T) {
	s := schedule.New(schedule.Config{})
	Schedule(context.Background(), s)
	for _, task := range s.Tasks() {
		if task.Expression != WakeCron || task.Repeat != 0 || !task.OnOneRunner {
			t.Errorf("%s runs on %q every %v, OnOneRunner %v: run scheduled work on WakeCron with OnOneRunner, since Laravel Cloud wakes the scaled-to-zero app for every scheduled task", task.Name, task.Expression, task.Repeat, task.OnOneRunner)
		}
	}
}
