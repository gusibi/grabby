package scraping

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-server/internal/application/xiaohongshu"
	"go-server/internal/domain/source"
	"go-server/internal/infrastructure/media"
	"go-server/internal/infrastructure/sqlite"
)

// 1x1 transparent PNG used by the media mirror tests.
var testPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")

func newTestImageServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestXiaohongshuProviderMirrorsImagesLocally(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	mediaDir := t.TempDir()
	s.SetMediaDir(mediaDir)
	imgSrv := newTestImageServer(t)

	xp := NewXiaohongshuProvider(s)
	xp.detailPause = 0
	published := time.Now().Add(-time.Hour).UnixMilli()
	img1 := imgSrv.URL + "/1.png"
	img2 := imgSrv.URL + "/2.png"

	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{{
			ID:         "media1",
			Title:      "多图笔记",
			Author:     "作者",
			LikedCount: "10",
			URL:        "https://www.xiaohongshu.com/explore/media1?xsec_token=tok",
		}}, nil
	}
	xp.fetchNoteFn = func(_ context.Context, _ string, _ XiaohongshuConfig) (*xiaohongshu.Note, error) {
		return &xiaohongshu.Note{
			ID:             "media1",
			Title:          "多图笔记",
			Desc:           "正文内容",
			Author:         "作者",
			LikedCount:     "10",
			CollectedCount: "2",
			CommentCount:   "1",
			PublishTime:    published,
			Images:         []string{img1, img2},
		}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	src := source.Source{ID: "src-xhs-media", Name: "小红书", Type: "xiaohongshu", Config: `{"mode":"search","query":"AI"}`, Category: "AI", Enabled: 1}
	insertTestSource(t, db, src)

	added, _, err := s.RunSource(context.Background(), src, "manual")
	if err != nil || added != 1 {
		t.Fatalf("RunSource: added=%d err=%v", added, err)
	}
	stored, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/media1")
	if err != nil || stored == nil {
		t.Fatalf("stored item missing: %v", err)
	}
	local, ok := xiaohongshuMediaMetadata(stored.Metadata)
	if !ok {
		t.Fatalf("metadata missing local_images: %s", stored.Metadata)
	}
	for i, raw := range []string{img1, img2} {
		want := fmt.Sprintf("/api/media/xiaohongshu/media1/%d", i)
		if local[raw] != want {
			t.Fatalf("local_images[%s] = %q, want %q (metadata: %s)", raw, local[raw], want, stored.Metadata)
		}
		rel := strings.TrimPrefix(want, media.MediaRoutePrefix)
		if !media.NewStore(mediaDir).Exists(rel) {
			t.Fatalf("mirrored image %s not found on disk", rel)
		}
	}
	if !strings.Contains(stored.Content, img1) || !strings.Contains(stored.Content, img2) {
		t.Fatalf("content lost original image URLs: %s", stored.Content)
	}
}

func TestXiaohongshuProviderBackfillsLocalImagesWithoutReopeningNote(t *testing.T) {
	db, _ := newBenchmarkDB(t)
	s := newFastScraper(db)
	mediaDir := t.TempDir()
	s.SetMediaDir(mediaDir)
	imgSrv := newTestImageServer(t)

	xp := NewXiaohongshuProvider(s)
	xp.detailPause = 0
	published := time.Now().Add(-time.Hour).UnixMilli()
	imgURL := imgSrv.URL + "/cover.png"

	detailCalls := 0
	xp.fetchFn = func(_ context.Context, _ source.Source, _ XiaohongshuConfig) ([]xiaohongshu.Note, error) {
		return []xiaohongshu.Note{{
			ID:             "old1",
			Title:          "旧笔记",
			Author:         "作者",
			LikedCount:     "10",
			CollectedCount: "2",
			CommentCount:   "1",
			PublishTime:    published,
			URL:            "https://www.xiaohongshu.com/explore/old1?xsec_token=tok",
		}}, nil
	}
	xp.fetchNoteFn = func(_ context.Context, _ string, _ XiaohongshuConfig) (*xiaohongshu.Note, error) {
		detailCalls++
		return &xiaohongshu.Note{ID: "old1", Title: "旧笔记", Desc: "新正文", Images: []string{imgURL}}, nil
	}
	if err := s.RegisterProvider(xp); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	src := source.Source{ID: "src-xhs-old", Name: "小红书", Type: "xiaohongshu", Config: `{"mode":"search","query":"AI"}`, Category: "AI", Enabled: 1}
	insertTestSource(t, db, src)

	metadata := fmt.Sprintf(`{"platform":"xiaohongshu","note_id":"old1","author":"作者","liked_count":"10","collected_count":"2","comment_count":"1","detail_fetched":true,"publish_time":%d,"images":["%s"]}`, published, imgURL)
	if _, err := db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID:     src.ID,
		OriginSource: "小红书 · 作者",
		Title:        "旧笔记",
		URL:          "https://www.xiaohongshu.com/explore/old1",
		Summary:      "旧正文",
		Content:      "旧正文\n\n![](" + imgURL + ")",
		Category:     "AI",
		Metadata:     metadata,
	}); err != nil {
		t.Fatalf("InsertScrapedItem: %v", err)
	}

	if _, _, err := s.RunSource(context.Background(), src, "manual"); err != nil {
		t.Fatalf("RunSource: %v", err)
	}
	if detailCalls != 0 {
		t.Fatalf("expected local image backfill without reopening the note, detailCalls=%d", detailCalls)
	}
	updated, err := db.FindScrapedItemByURLPrefix("https://www.xiaohongshu.com/explore/old1")
	if err != nil || updated == nil {
		t.Fatalf("updated item missing: %v", err)
	}
	local, ok := xiaohongshuMediaMetadata(updated.Metadata)
	if !ok || local[imgURL] != "/api/media/xiaohongshu/old1/0" {
		t.Fatalf("expected backfilled local_images, got metadata: %s", updated.Metadata)
	}
	if updated.Content != "旧正文\n\n![]("+imgURL+")" {
		t.Fatalf("backfill unexpectedly rewrote content: %q", updated.Content)
	}
}
