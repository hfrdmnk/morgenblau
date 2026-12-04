package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"sort"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"app/cutover"
	"app/newsletters"
)

type CutoverImport struct {
	from          string
	dryRun        bool
	existingUsers bool
}

var errDryRun = errors.New("dry run")

func (*CutoverImport) Name() string { return "cutover:import" }
func (*CutoverImport) Description() string {
	return "Import app/'s SQLite database into Postgres once, at the cutover"
}

func (i *CutoverImport) Flags(flags *flag.FlagSet) {
	flags.StringVar(&i.from, "from", "", "Path to app/'s SQLite `database` (a checkpointed copy, never the live file)")
	flags.BoolVar(&i.dryRun, "dry-run", false, "Import inside a transaction, report, then roll everything back")
	flags.BoolVar(&i.existingUsers, "allow-existing-users", false, "Import even though users already exist; DIDs in the archive must still be new")
}

func (i *CutoverImport) Run(ctx context.Context, c *console.Console) error {
	if i.from == "" {
		return errors.New("--from is required: the path to app/'s SQLite database")
	}
	archive, err := cutover.Open(i.from)
	if err != nil {
		return err
	}
	defer archive.Close()

	existing, err := db.Table("users").Count(ctx)
	if err != nil {
		return err
	}
	if existing > 0 && !i.existingUsers {
		return fmt.Errorf("the database already holds %d users, so the import has run or readers signed in first; pass --allow-existing-users to import beside them", existing)
	}

	report, err := cutover.Inventory(ctx, archive, newsletters.ArchiveTables)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		imported, err := i.importAll(ctx, archive)
		report = append(imported, report...)
		if err != nil {
			return err
		}
		if i.dryRun {
			return errDryRun
		}
		return cutover.ResetSequences(ctx)
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return err
	}

	for _, table := range report {
		printImported(c, table)
	}
	if i.dryRun {
		c.Warn("Dry run: rolled back, nothing was written.")
		return nil
	}
	c.Successf("Imported %s into Postgres.", i.from)
	return nil
}

func (i *CutoverImport) importAll(ctx context.Context, archive *db.DB) ([]cutover.Imported, error) {
	owners, err := newsletters.ArchiveOwners(ctx, archive)
	if err != nil {
		return nil, err
	}
	readers, report, err := cutover.ImportReaders(ctx, archive, owners)
	if err != nil {
		return report, err
	}
	reading, err := cutover.ImportReading(ctx, archive, readers)
	report = append(report, reading...)
	if err != nil {
		return report, err
	}
	webSources, err := cutover.ImportWebSources(ctx, archive, readers)
	report = append(report, webSources...)
	if err != nil {
		return report, err
	}
	private, err := newsletters.ImportArchive(ctx, archive, readers)
	for _, table := range private {
		report = append(report, cutover.Imported(table))
	}
	return report, err
}

func printImported(c *console.Console, table cutover.Imported) {
	skipped := 0
	reasons := make([]string, 0, len(table.Skipped))
	for reason, n := range table.Skipped {
		skipped += n
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	c.Linef("%-40s read %6d  written %6d  skipped %6d", table.Table, table.Read, table.Written, skipped)
	for _, reason := range reasons {
		c.Linef("    %6d skipped: %s", table.Skipped[reason], reason)
	}
}
