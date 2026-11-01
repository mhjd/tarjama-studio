// Explicit rollout aid; default is a count-only report, not a live migration.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"tarjama/web/internal/studio"
	"time"
)

func main() {
	apply := flag.Bool("enqueue", false, "enqueue missing French translations; requires rollout authorization")
	limit := flag.Int("limit", 100, "maximum projects per batch")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dsn, e := studio.LoadDatabaseURL()
	if e != nil {
		fmt.Fprintln(os.Stderr, "Configuration DB indisponible")
		os.Exit(1)
	}
	s, e := studio.Open(ctx, dsn)
	if e != nil {
		fmt.Fprintln(os.Stderr, "Base indisponible")
		os.Exit(1)
	}
	defer s.DB.Close()
	n, e := s.BackfillReview(ctx, *apply, *limit)
	if e != nil {
		fmt.Fprintln(os.Stderr, "Reprise non terminée ; inspecter les états avant de continuer")
		os.Exit(1)
	}
	fmt.Printf("projects=%d enqueued=%t limit=%d\n", n, *apply, *limit)
}
