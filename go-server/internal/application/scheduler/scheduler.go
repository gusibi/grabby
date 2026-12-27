package scheduler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	appai "go-server/internal/application/ai"
	"go-server/internal/application/scraping"
	"go-server/internal/application/workspace"
	"go-server/internal/config"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/sqlite"
)

type Scheduler struct {
	mu           sync.Mutex
	cleanupMu    sync.Mutex
	cron         *cron.Cron
	db           *sqlite.Database
	scraper      *scraping.Scraper
	logger       *zap.Logger
	entryMap     map[string]cron.EntryID
	dailyManager *appai.AIDailyManager

	flightMu    sync.Mutex
	inFlight    map[string]bool
	sem         chan struct{}
	runSourceFn func(ctx context.Context, src source.Source, trigger string) (int, error)
}

func NewScheduler(db *sqlite.Database, scraper *scraping.Scraper, dailyManager *appai.AIDailyManager, logger *zap.Logger) *Scheduler {
	c := cron.New()
	return &Scheduler{
		cron:         c,
		db:           db,
		scraper:      scraper,
		logger:       logger,
		entryMap:     make(map[string]cron.EntryID),
		dailyManager: dailyManager,
		inFlight:     make(map[string]bool),
		sem:          make(chan struct{}, DefaultCatchupConcurrency),
	}
}

func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sources, err := s.db.GetSources()
	if err != nil {
		return err
	}

	for _, src := range sources {
		if src.Enabled == 1 {
			s.scheduleSource(src)
		}
	}

	_, err = s.cron.AddFunc("0 3 * * *", s.runCleanup)
	if err != nil {
		s.logger.Error("Failed to schedule cleanup job", zap.Error(err))
	}

	s.reloadDigestJobsLocked()

	if _, err = s.cron.AddFunc("* * * * *", func() { s.runWorkspaces(time.Now()) }); err != nil {
		return err
	}
	s.cron.Start()
	// Catch up retention cleanup on launch: a desktop app that is closed at
	// 03:00 would otherwise never run the daily job. Skip when it already ran
	// recently so repeatedly opening the app does not rescan workspace history.
	go s.runStartupCleanup()
	go s.runWorkspaces(time.Now())
	s.logger.Info("Scheduler started successfully")
	return nil
}

// ReloadDigestJobs re-registers morning/evening digest jobs from the current
// AI settings, so schedule and enable changes apply immediately without a
// restart. Called by the AI settings save endpoint.
func (s *Scheduler) ReloadDigestJobs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadDigestJobsLocked()
}

func (s *Scheduler) reloadDigestJobsLocked() {
	for _, key := range []string{"digest:morning", "digest:evening"} {
		if id, ok := s.entryMap[key]; ok {
			s.cron.Remove(id)
			delete(s.entryMap, key)
		}
	}
	if s.dailyManager == nil || !config.GetSettings().AISettings.Enabled {
		return
	}
	aiSettings := config.GetSettings().AISettings

	if aiSettings.MorningReportEnabled {
		morningCron := timeToCronExpr(aiSettings.MorningReportTime)
		entryID, err := s.cron.AddFunc(morningCron, func() {
			settings := config.GetSettings().AISettings
			s.logger.Info("Starting morning AI report generation job...")
			runCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			now := time.Now()
			dateStr := now.Format("2006-01-02")
			parts := splitTime(settings.MorningReportTime)
			end := time.Date(now.Year(), now.Month(), now.Day(), parts[0], parts[1], 0, 0, now.Location())
			start := end.Add(-24 * time.Hour)
			if _, err := s.dailyManager.GenerateRangedReport(runCtx, dateStr, "morning", start, end); err != nil {
				s.logger.Error("Scheduled morning AI report generation failed", zap.String("date", dateStr), zap.Error(err))
			} else {
				s.logger.Info("Scheduled morning AI report generation finished successfully", zap.String("date", dateStr))
			}
		})
		if err != nil {
			s.logger.Error("Failed to schedule morning AI report job", zap.Error(err))
		} else {
			s.entryMap["digest:morning"] = entryID
			s.logger.Info("Scheduled morning AI report job", zap.String("cron", morningCron))
		}
	}

	if aiSettings.EveningReportEnabled {
		eveningCron := timeToCronExpr(aiSettings.EveningReportTime)
		entryID, err := s.cron.AddFunc(eveningCron, func() {
			settings := config.GetSettings().AISettings
			s.logger.Info("Starting evening AI report generation job...")
			runCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()
			now := time.Now()
			dateStr := now.Format("2006-01-02")
			mp := splitTime(settings.MorningReportTime)
			ep := splitTime(settings.EveningReportTime)
			start := time.Date(now.Year(), now.Month(), now.Day(), mp[0], mp[1], 0, 0, now.Location())
			end := time.Date(now.Year(), now.Month(), now.Day(), ep[0], ep[1], 0, 0, now.Location())
			if _, err := s.dailyManager.GenerateRangedReport(runCtx, dateStr, "evening", start, end); err != nil {
				s.logger.Error("Scheduled evening AI report generation failed", zap.String("date", dateStr), zap.Error(err))
			} else {
				s.logger.Info("Scheduled evening AI report generation finished successfully", zap.String("date", dateStr))
			}
		})
		if err != nil {
			s.logger.Error("Failed to schedule evening AI report job", zap.Error(err))
		} else {
			s.entryMap["digest:evening"] = entryID
			s.logger.Info("Scheduled evening AI report job", zap.String("cron", eveningCron))
		}
	}
}

const cleanupLastRunKey = "database_cleanup_last_run"

func (s *Scheduler) runStartupCleanup() {
	raw, err := s.db.GetSetting(cleanupLastRunKey, "")
	if err == nil {
		if at, parseErr := time.Parse(time.RFC3339, raw); parseErr == nil && time.Since(at) < 20*time.Hour {
			return
		}
	}
	s.runCleanup()
}

func (s *Scheduler) runCleanup() {
	s.cleanupMu.Lock()
	defer s.cleanupMu.Unlock()
	days := config.RetentionDays()
	s.logger.Info("Starting daily database cleanup job...", zap.Int("retention_days", days))
	if err := s.db.CleanupOldDataWithRetention(days); err != nil {
		s.logger.Error("Database cleanup failed", zap.Error(err))
		return
	}
	_ = s.db.SaveSetting(cleanupLastRunKey, time.Now().UTC().Format(time.RFC3339))
	s.logger.Info("Database cleanup finished successfully", zap.Int("retention_days", days))
}

func (s *Scheduler) Stop() context.Context {
	s.logger.Info("Stopping scheduler...")
	return s.cron.Stop()
}

func (s *Scheduler) AddOrUpdateSource(src source.Source) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, exists := s.entryMap[src.ID]; exists {
		s.cron.Remove(entryID)
		delete(s.entryMap, src.ID)
		s.logger.Info("Removed old cron task for source", zap.String("id", src.ID))
	}

	if src.Enabled == 1 {
		s.scheduleSource(src)
	}
}

func (s *Scheduler) RemoveSource(sourceID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, exists := s.entryMap[sourceID]; exists {
		s.cron.Remove(entryID)
		delete(s.entryMap, sourceID)
		s.logger.Info("Removed cron task for source", zap.String("id", sourceID))
	}
}

func (s *Scheduler) scheduleSource(src source.Source) {
	entryID, err := s.cron.AddFunc(src.Schedule, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		// Reload before each run so conditional GET headers (ETag/Last-Modified)
		// and edited config take effect for scheduled fetches.
		latest, err := s.db.GetSource(src.ID)
		if err != nil || latest == nil || latest.Enabled != 1 {
			return
		}
		_, _, _ = s.executeSource(ctx, *latest, "scheduled")
	})

	if err != nil {
		s.logger.Error("Failed to schedule source cron job", zap.String("id", src.ID), zap.String("schedule", src.Schedule), zap.Error(err))
		return
	}

	s.entryMap[src.ID] = entryID
	s.logger.Info("Scheduled cron task for source", zap.String("id", src.ID), zap.String("schedule", src.Schedule))
}

func timeToCronExpr(hhmm string) string {
	parts := splitTime(hhmm)
	return fmt.Sprintf("%d %d * * *", parts[1], parts[0])
}

func splitTime(hhmm string) [2]int {
	hour, min := 0, 0
	if len(hhmm) >= 5 {
		fmt.Sscanf(hhmm[:2], "%d", &hour)
		fmt.Sscanf(hhmm[3:5], "%d", &min)
	}
	return [2]int{hour, min}
}

// Read settings on each tick so edits and archives need no service restart.
func (s *Scheduler) runWorkspaces(now time.Time) {
	list, err := s.db.Workspaces()
	if err != nil {
		s.logger.Warn("Workspace schedule lookup failed", zap.Error(err))
		return
	}
	for _, w := range list {
		if w.Archived || w.DailyAt == "" || w.DailyAt > now.Format("15:04") {
			continue
		}
		if done, err := s.db.WorkspaceScheduled(w.ID, now.Format("2006-01-02")); err != nil || done {
			continue
		}
		// Catch up any missed/due sources for this workspace before freezing
		// today's scheduled snapshot so wake-from-sleep never locks stale data.
		catchupCtx, cancel := context.WithTimeout(context.Background(), DefaultCatchupTimeout)
		summary := s.CatchUpWorkspace(catchupCtx, w.ID, now)
		cancel()

		completeness := "complete"
		var missingParts []string
		if len(summary.FailedSources) > 0 {
			completeness = "partial"
			missingParts = append(missingParts, "采集失败: "+strings.Join(summary.FailedSources, ", "))
		}
		if summary.TimedOut {
			completeness = "partial"
			missingParts = append(missingParts, "部分数据源补跑超时")
		}
		if _, err := workspace.RunWithStatus(s.db, w.ID, "scheduled", now, completeness, strings.Join(missingParts, " · ")); err != nil {
			s.logger.Warn("Workspace refresh failed", zap.Int64("workspace", w.ID), zap.Error(err))
		}
	}
}
