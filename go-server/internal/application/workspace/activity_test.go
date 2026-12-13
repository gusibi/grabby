package workspace

import "testing"

func TestActivityTrackerLifecycle(t *testing.T) {
	tr := NewActivityTracker()
	id := tr.Start(7, "cluster", "AI 归类", "开始归类", 60)
	if tr.Start(7, "collect", "other", "", 1) != 0 || tr.Start(8, "collect", "other", "", 1) == 0 {
		t.Fatal("task lock must be workspace scoped")
	}
	tr.Update(7, id, 30, 60, "处理中 30/60")
	tr.Log(7, id, "info", "已调用模型 %s", "demo")

	snap := tr.Snapshot(7)
	if snap.Active == nil || !snap.Active.Running || snap.Active.Done != 30 || len(snap.Active.Logs) != 2 {
		t.Fatalf("unexpected active snapshot: %+v", snap.Active)
	}

	tr.Finish(7, id, "归类完成 60 条", "")
	snap = tr.Snapshot(7)
	if snap.Active != nil {
		t.Fatalf("expected active cleared after Finish, got %+v", snap.Active)
	}
	if len(snap.History) != 1 || snap.History[0].Summary != "归类完成 60 条" || len(snap.History[0].Logs) != 3 {
		t.Fatalf("unexpected history: %+v", snap.History)
	}
}
