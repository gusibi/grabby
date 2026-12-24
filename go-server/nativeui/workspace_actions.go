package nativeui

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"go-server/internal/domain/curation"
)

var deskStatuses = []string{"", "adopted", "done", "ignored"}

func (s *workspaceState) applySamples(states map[int64]string) {
	byItem := map[int64]*curation.TopicSample{}
	if len(s.runs) > 1 {
		for i := range s.runs[1].Groups {
			g := &s.runs[1].Groups[i]
			for _, id := range g.IDs {
				byItem[id] = g
			}
		}
	}
	for i := range s.topics {
		t := &s.topics[i]
		overlaps := map[*curation.TopicSample]int{}
		best := 0
		for _, it := range t.items {
			if t.status == "" {
				t.status = states[it.ID]
			}
			if g := byItem[it.ID]; g != nil {
				overlaps[g]++
				if overlaps[g] > best {
					best = overlaps[g]
					t.comparison = g
				}
			}
		}
	}
}

func (t deskTopic) ids() []int64 {
	ids := make([]int64, len(t.items))
	for i, it := range t.items {
		ids[i] = it.ID
	}
	return ids
}

type topicChange struct {
	ids                  []int64
	before, after, title string
}

func (d *workspaceState) topicList() []int {
	if d.allTopics {
		return d.visible()
	}
	return d.dailyPicks()
}

// Keep the same topic selected when a filter changes its position.
func (d *workspaceState) filterTopics(change func()) {
	list := d.topicList()
	current := -1
	if d.selected >= 0 && d.selected < len(list) {
		current = list[d.selected]
	}
	change()
	d.visibleLimit = 0
	d.selected = max(0, slices.Index(d.topicList(), current))
}

func (d *workspaceState) openStage(stage int) {
	d.filterTopics(func() {
		d.navigate("topics")
		d.detail = false
		d.stage = stage
		d.platform = ""
		d.onlyIdeas = false
		d.filter = 0
	})
}

func (d *workspaceState) stageOptions() []string {
	labels := append([]string{tr("Active topics")}, stageLabels()...)
	counts := make([]int, len(labels))
	for _, t := range d.topics {
		if t.status != "ignored" {
			counts[0]++
		}
		counts[stageIndex(t.status)+1]++
	}
	for i := range labels {
		labels[i] = fmt.Sprintf("%s (%d)", labels[i], counts[i])
	}
	return labels
}

func (d *workspaceState) applyTopicChange(change topicChange, undo bool) {
	before, after := change.before, change.after
	if undo {
		before, after = after, before
	}
	for index, t := range d.topics {
		if t.status != before || !slices.Equal(t.ids(), change.ids) {
			continue
		}
		current := d.topicList()
		selected := -1
		if d.selected >= 0 && d.selected < len(current) {
			selected = current[d.selected]
		}
		d.topics[index].status = after
		next := d.topicList()
		pos := slices.Index(next, index)
		if undo {
			d.undoTopic = nil
		} else if pos < 0 || after == "done" || after == "ignored" {
			d.undoTopic = &change
		} else if d.undoTopic != nil && slices.Equal(d.undoTopic.ids, change.ids) {
			d.undoTopic = nil
		}
		if d.history || d.weekly || d.chat || d.showRuns {
			return
		}
		if undo && pos >= 0 {
			d.selected = pos
			d.detail = true
			return
		}
		if i := slices.Index(next, selected); i >= 0 {
			d.selected = i
		} else {
			d.selected = max(0, min(d.selected, len(next)-1))
			d.detail = false
		}
		return
	}
	d.undoTopic = nil
}

func (a *App) markDeskTopic(t deskTopic, status string) {
	if status == t.status || len(t.items) == 0 {
		return
	}
	a.saveTopicChange(topicChange{ids: t.ids(), title: t.items[0].Title, before: t.status, after: status}, false)
}

func (a *App) saveTopicChange(change topicChange, undo bool) {
	d := &a.desk
	if d.marking {
		return
	}
	d.marking = true
	seq := d.seq
	state := change.after
	if undo {
		state = change.before
	}
	update := curation.TopicUpdate{IDs: change.ids, State: state}
	path := fmt.Sprintf("/api/workspaces/%d/state", d.active.ID)
	go func() {
		err := a.client.post(path, update, nil)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.marking = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			d.applyTopicChange(change, undo)
		})
	}()
}

func (s *workspaceState) chatIDs() []int64 {
	var ids []int64
	for _, t := range s.topics {
		if t.status == "ignored" {
			continue
		}
		ids = append(ids, t.items[0].ID)
		if len(ids) == 8 {
			break
		}
	}
	return ids
}

func (a *App) askDesk() {
	d := &a.desk
	ids := d.chatIDs()
	if len(ids) == 0 || strings.TrimSpace(d.question) == "" {
		a.notifyErr(tr("Add a question and at least one available topic."))
		return
	}
	a.submitDesk(curation.Generation{WorkspaceID: d.active.ID, ItemIDs: ids, Format: "chat", Question: d.question})
}

func redditThreadURL(t deskTopic) string {
	for _, it := range t.items {
		u, err := url.Parse(it.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			continue
		}
		switch strings.ToLower(u.Hostname()) {
		case "reddit.com", "www.reddit.com", "old.reddit.com":
			if strings.Contains(u.Path, "/comments/") {
				u.RawQuery = ""
				u.Fragment = ""
				return u.String()
			}
		}
	}
	return ""
}

type deskComment struct {
	Body    string
	Replies []deskComment
}

func commentLines(comments []deskComment) string {
	lines := []string{}
	remaining := 12000
	var walk func([]deskComment)
	walk = func(list []deskComment) {
		for _, c := range list {
			if len(lines) >= 80 || remaining < 2 {
				return
			}
			text := strings.Join(strings.Fields(c.Body), " ")
			if text != "" && text != "[removed]" && text != "[deleted]" {
				line := []rune(text)
				line = line[:min(len(line), 500, remaining-1)]
				lines = append(lines, string(line))
				remaining -= len(line) + 1
			}
			walk(c.Replies)
		}
	}
	walk(comments)
	return strings.Join(lines, "\n")
}

func (a *App) fetchDeskComments(link string) {
	d := &a.desk
	if d.taskBusy() || link == "" || strings.TrimSpace(d.comments) != "" {
		return
	}
	seq := d.seq
	topic := d.commentTopic
	d.generating = true
	d.statusNote = tr("Loading Reddit comments…")
	go func() {
		var thread struct{ Comments []deskComment }
		err := a.client.postLong("/api/reddit/thread", map[string]string{"url": link}, &thread)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.generating = false
			d.statusNote = ""
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if topic != d.commentTopic || d.comments != "" {
				return
			}
			d.comments = commentLines(thread.Comments)
			if d.comments == "" {
				a.notifyErr(tr("No readable comments found."))
			}
		})
	}()
}

func (a *App) splitTopicItem(itemID int64) {
	a.postTopicGroup("split", []int64{itemID})
}

func (a *App) mergeTopicItems(ids []int64) {
	a.postTopicGroup("merge", ids)
}

func (a *App) postTopicGroup(action string, ids []int64) {
	d := &a.desk
	if d.active.ID == 0 || d.busy || len(ids) == 0 {
		return
	}
	d.marking = true
	wsID := d.active.ID
	seq := d.seq
	path := fmt.Sprintf("/api/workspaces/%d/topics/group", wsID)
	payload := map[string]any{"action": action, "item_ids": ids}
	go func() {
		var board clusterBoardPayload
		err := a.client.post(path, payload, &board)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.marking = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if action == "split" {
				a.notify(tr("Item split into its own topic"))
			} else if action == "merge" {
				a.notify(tr("Topics merged"))
			}
			a.openDesk(wsID, false)
		})
	}()
}
