package scraping

import (
	"context"
	"sync"

	"go.uber.org/zap"

	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

// itemSink lets an adapter persist one discovered item at a time instead of
// buffering a whole run. The Twitter adapter uses it to write base tweets
// immediately and later update each row when optional article enrichment
// completes.
type itemSink interface {
	Emit(it item.ScrapedItem, rep ItemReport) (itemID int64, logItemID int64, added bool)
	EmitReport(rep ItemReport) int64
	Update(itemID, logItemID int64, updated *item.ScrapedItem, rep ItemReport)
	Progress(note string)
	SetSummaryHint(note string)
}

type streamingAdapter interface {
	FetchStreaming(ctx context.Context, src source.Source, sink itemSink) (added int, note string, err error)
}

type itemSinkContextKey struct{}

func withRunItemSink(ctx context.Context, sink *runItemSink) context.Context {
	return context.WithValue(ctx, itemSinkContextKey{}, sink)
}

func runItemSinkFromContext(ctx context.Context) *runItemSink {
	sink, _ := ctx.Value(itemSinkContextKey{}).(*runItemSink)
	return sink
}

// runItemSink persists items/reports through Scraper's normal save path while
// keeping the current scrapeRun in sync for live log display.
type runItemSink struct {
	scraper *Scraper
	src     source.Source
	run     *scrapeRun

	mu              sync.Mutex
	enqueueOnUpdate map[int64]bool
}

func newRunItemSink(s *Scraper, src source.Source, run *scrapeRun) *runItemSink {
	return &runItemSink{scraper: s, src: src, run: run, enqueueOnUpdate: map[int64]bool{}}
}

func reportHasPendingText(rep ItemReport) bool {
	for _, t := range rep.Texts {
		if t.Status == "pending" {
			return true
		}
	}
	return false
}

func markPendingArticleSkipped(rep ItemReport, reason string) ItemReport {
	for i := range rep.Texts {
		if rep.Texts[i].Kind == "article" {
			rep.Texts[i].Status = "skipped"
			rep.Texts[i].Reason = reason
			rep.Texts[i].Stage = ""
			rep.Texts[i].Chars = 0
		}
	}
	return rep
}

func (s *runItemSink) Emit(it item.ScrapedItem, rep ItemReport) (int64, int64, bool) {
	deferAI := reportHasPendingText(rep)
	added, finalRep, itemID, enqueueAfter := s.scraper.persistAdapterItem(s.src, it, rep, true, deferAI)
	rowID := s.run.addImmediate(finalRep)
	if enqueueAfter && itemID > 0 {
		s.mu.Lock()
		s.enqueueOnUpdate[itemID] = true
		s.mu.Unlock()
	}
	s.run.syncLive()
	return itemID, rowID, added > 0
}

func (s *runItemSink) EmitReport(rep ItemReport) int64 {
	rowID := s.run.addImmediate(rep)
	s.run.syncLive()
	return rowID
}

func (s *runItemSink) Update(itemID, logItemID int64, updated *item.ScrapedItem, rep ItemReport) {
	if updated != nil && itemID > 0 {
		if err := s.scraper.db.UpdateScrapedItemFromScrape(itemID, updated.Title, updated.Summary,
			updated.Content, updated.Category, updated.Metadata, updated.PublishedAt); err != nil {
			s.scraper.logger.Warn("Failed to save enriched item content", zap.Int64("item_id", itemID), zap.Error(err))
			rep = markPendingArticleSkipped(rep, "扩展内容写入失败，已保留基础内容："+err.Error())
		}
	}
	rep.ItemID = itemID
	s.run.updatePersisted(logItemID, rep)

	s.mu.Lock()
	enqueue := s.enqueueOnUpdate[itemID]
	delete(s.enqueueOnUpdate, itemID)
	s.mu.Unlock()
	if enqueue && s.scraper.aiEngine != nil {
		s.scraper.aiEngine.Enqueue(itemID)
	}
	s.run.syncLive()
}

func (s *runItemSink) Progress(note string) {
	s.run.setProgress(note)
}

func (s *runItemSink) SetSummaryHint(note string) {
	s.run.setSummaryHint(note)
}

// memoryItemSink keeps the old batch FetchWithReports API working by collecting
// the same incremental events in memory.
type memoryItemSink struct {
	items   []item.ScrapedItem
	reports []ItemReport
	note    string
}

func (m *memoryItemSink) Emit(it item.ScrapedItem, rep ItemReport) (int64, int64, bool) {
	m.items = append(m.items, it)
	m.reports = append(m.reports, rep)
	return int64(len(m.items)), int64(len(m.reports)), rep.Status == "stored"
}

func (m *memoryItemSink) EmitReport(rep ItemReport) int64 {
	m.reports = append(m.reports, rep)
	return int64(len(m.reports))
}

func (m *memoryItemSink) Update(itemID, logItemID int64, updated *item.ScrapedItem, rep ItemReport) {
	if updated != nil && itemID >= 1 && int(itemID) <= len(m.items) {
		m.items[itemID-1] = *updated
	}
	if logItemID >= 1 && int(logItemID) <= len(m.reports) {
		m.reports[logItemID-1] = rep
	}
}

func (m *memoryItemSink) Progress(string) {}

func (m *memoryItemSink) SetSummaryHint(note string) { m.note = note }
