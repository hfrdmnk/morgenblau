package commands

import (
	"context"
	"errors"
	"flag"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/services"
	"app/webfeedeval"
)

type WebfeedEval struct {
	opts webfeedeval.Options
}

func (*WebfeedEval) Name() string { return "webfeed:eval" }

func (*WebfeedEval) Description() string {
	return "Evaluate feed generation against a list of sites and print the results as JSON"
}

func (e *WebfeedEval) Flags(flags *flag.FlagSet) { e.opts.Bind(flags) }

func (*WebfeedEval) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "sites.json", Description: "The sites to evaluate", Required: true}}
}

func (e *WebfeedEval) Run(ctx context.Context, c *console.Console) error {
	err := webfeedeval.Main(ctx, c.Args[0], e.opts, services.From(ctx).Claude.APIKey, c.Stdout())
	if usage, ok := errors.AsType[webfeedeval.UsageError](err); ok {
		c.Error(usage.Error())
		return console.Exit(2)
	}
	return err
}
