package scheduler

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	"go-server/internal/domain/source"
)

const (
	DefaultCatchupConcurrency = 4
	DefaultCatchupBackoff     = 15 * time.Minute
	DefaultPendingPollGap     = 30 * time.Second
	DefaultCatchupTimeout     = 90 * time.Second
)

type CatchUpSummary struct {
	Checked         int      `json:"checked"`
	Fetched         int      `json:"fetched"`
	Added           int      `json:"added"`
	SkippedPaid     int      `json:"skipped_paid"`
	SkippedInFlight int      `json:"skipped_in_flight"`
	FailedSources   []string `json:"failed_sources,omitempty"`
	TimedOut        bool     `json:"timed_out,omitempty"`
}

func (s *Scheduler) SetRunSourceFunc(fn func(ctx context.Context, src source.Source, trigger string) (int, error)) {
	s.flightMu.Lock()
	defer s.flightMu.Unlock()
	s.runSourceFn = fn
}

func (s *Scheduler) tryAcquireSource(id string) bool {
	s.flightMu.Lock()
	defer s.flightMu.Unlock()
	if s.inFlight == nil {
		s.inFlight = map[string]bool{}
	}
	if s.inFlight[id] {
		return false
	}
	s.inFlight[id] = true
	return true
}

func (s *Scheduler) releaseSource(id string) {
	s.flightMu.Lock()
	delete(s.inFlight, id)
	s.flightMu.Unlock()
}

func (s *Scheduler) executeSource(ctx context.Context, src source.Source, trigger string) (added int, ran bool, err error) {
	if !s.tryAcquireSource(src.ID) {
		return 0, false, nil
	}
	defer s.releaseSource(src.ID)

	if s.sem != nil {
		select {
		case s.sem <- struct{}{}:
			defer func() { <-s.sem }()
		case <-ctx.Done():
			return 0, false, ctx.Err()
		}
	}

	s.flightMu.Lock()
	fn := s.runSourceFn
	s.flightMu.Unlock()

	if fn != nil {
		n, runErr := fn(ctx, src, trigger)
		return n, true, runErr
	}
	if s.scraper == nil {
		return 0, false, nil
	}
	n, runErr := s.scraper.ScrapeSourceWithTrigger(ctx, src, trigger)
	return n, true, runErr
}

// isPaidSource reports whether a source is a paid plugin (currently Monid)
// and whether it has an explicit positive recurring budget (max_cost > 0).
func isPaidSource(src source.Source) (paid bool, authorized bool) {
	if !strings.EqualFold(strings.TrimSpace(src.Type), "monid") {
		return false, true
	}
	var cfg map[string]any
	if json.Unmarshal([]byte(src.Config), &cfg) != nil {
		return true, false
	}
	if v, ok := cfg["max_cost"]; ok {
		switch n := v.(type) {
		case float64:
			return true, n > 0
		case int:
			return true, n > 0
		}
	}
	return true, false
}

// SourceDue reports whether an enabled source has missed at least one scheduled
// run (or has never fetched / has a pending async job ready to poll).
// Returns (due, skippedBecauseUnauthorizedPaid).
func SourceDue(src source.Source, now time.Time) (bool, bool) {
	if src.Enabled != 1 || strings.TrimSpace(src.Schedule) == "" {
		return false, false
	}
	paid, authorized := isPaidSource(src)
	if paid && !authorized {
		return false, true
	}

	// Pending async jobs (e.g. Monid) are ready to continue polling after a short gap.
	if src.LastFetchStatus != nil && *src.LastFetchStatus == "pending" {
		if src.LastFetchAt == nil || now.Sub(*src.LastFetchAt) >= DefaultPendingPollGap {
			return true, false
		}
		return false, false
	}

	// Error backoff prevents tight retry loops when a source is down or auth expired.
	if src.LastFetchStatus != nil && *src.LastFetchStatus == "error" && src.LastFetchAt != nil {
		if now.Sub(*src.LastFetchAt) < DefaultCatchupBackoff {
			return false, false
		}
	}

	// Never fetched yet -> schedule initial fetch.
	if src.LastFetchAt == nil || src.LastFetchAt.IsZero() {
		return true, false
	}

	sched, err := cron.ParseStandard(src.Schedule)
	if err != nil {
		return false, false
	}
	nextDue := sched.Next(src.LastFetchAt.In(now.Location()))
	return !nextDue.After(now), false
}

// CatchUpWorkspace runs a single catch-up fetch for each due enabled source
// bound to the given workspace, respecting deduplication, concurrency, backoff,
// and paid-source authorization.
func (s *Scheduler) CatchUpWorkspace(ctx context.Context, workspaceID int64, now time.Time) CatchUpSummary {
	var summary CatchUpSummary
	if s.db == nil || (s.scraper == nil && s.runSourceFn == nil) {
		return summary
	}
	included, _, err := s.db.WorkspaceSources(workspaceID)
	if err != nil {
		return summary
	}
	ids := make([]string, 0, len(included))
	for _, st := range included {
		if st.Enabled {
			ids = append(ids, st.ID)
		}
	}
	return s.CatchUpSourceIDs(ctx, ids, now)
}

// CatchUpSourceIDs checks the given source IDs and fetches those that are due.
func (s *Scheduler) CatchUpSourceIDs(ctx context.Context, sourceIDs []string, now time.Time) CatchUpSummary {
	var summary CatchUpSummary
	if s.db == nil || len(sourceIDs) == 0 || (s.scraper == nil && s.runSourceFn == nil) {
		return summary
	}
	var due []source.Source
	for _, id := range sourceIDs {
		src, err := s.db.GetSource(id)
		if err != nil || src == nil {
			continue
		}
		summary.Checked++
		isDue, skippedPaid := SourceDue(*src, now)
		if skippedPaid {
			summary.SkippedPaid++
			continue
		}
		if isDue {
			due = append(due, *src)
		}
	}
	if len(due) == 0 {
		return summary
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, src := range due {
		wg.Add(1)
		go func(src source.Source) {
			defer wg.Done()
			added, ran, err := s.executeSource(ctx, src, "scheduled")
			mu.Lock()
			defer mu.Unlock()
			if !ran {
				if err != nil && ctx.Err() != nil {
					summary.TimedOut = true
				} else {
					summary.SkippedInFlight++
				}
				return
			}
			summary.Fetched++
			summary.Added += added
			if err != nil {
				summary.FailedSources = append(summary.FailedSources, src.Name)
				if s.logger != nil {
					s.logger.Warn("Catch-up source fetch failed", zap.String("source", src.ID), zap.Error(err))
				}
			}
		}(src)
	}
	wg.Wait()
	if ctx.Err() != nil {
		summary.TimedOut = true
	}
	return summary
}
