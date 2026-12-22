package httpiface

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"

	"go-server/internal/application/scheduler"
	"go-server/internal/application/workspace"
	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

func registerWorkspaces(api *echo.Group, d Dependencies) {
	api.GET("/workspaces", func(c echo.Context) error {
		list, err := d.DB.Workspaces()
		if err != nil {
			return detailErr(c, 500, "无法读取工作台")
		}
		return c.JSON(200, list)
	})
	api.POST("/workspaces/preview", func(c echo.Context) error {
		var w curation.Workspace
		if c.Bind(&w) != nil || len(w.Brief.Groups)+len(w.Brief.SourceIDs) > 400 || w.Brief.Hours < 0 || w.Brief.Hours > 8760 || len(w.Brief.Include)+len(w.Brief.Exclude) > 6000 {
			return detailErr(c, 400, "请检查筛选范围")
		}
		items, err := d.DB.PreviewMaterials(w.Feed, w.Brief)
		if err != nil {
			return detailErr(c, 400, "无法预览，请检查所选频道")
		}
		sources := map[string]bool{}
		for _, it := range items {
			sources[it.SourceID] = true
		}
		return c.JSON(200, echo.Map{"items": len(items), "sources": len(sources)})
	})
	api.GET("/workspaces/:id/notes", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		notes, err := d.DB.WorkspaceNotes(id)
		if err != nil {
			return detailErr(c, 500, "读取笔记失败")
		}
		return c.JSON(200, notes)
	})
	api.POST("/workspaces/:id/notes", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var n struct {
			Item int64
			Body string
		}
		if c.Bind(&n) != nil || n.Item <= 0 || len([]rune(n.Body)) > 1200 {
			return detailErr(c, 400, "笔记最多 1200 字")
		}
		if err = d.DB.SaveWorkspaceNote(id, n.Item, n.Body); err != nil {
			return detailErr(c, 409, "笔记未保存，请检查话题是否存在")
		}
		return c.JSON(200, true)
	})
	api.POST("/workspaces", func(c echo.Context) error {
		var w curation.Workspace
		if c.Bind(&w) != nil || strings.TrimSpace(w.Name) == "" || len(w.Name) > 240 || len(w.Goal) > 3000 {
			return detailErr(c, 400, "请填写工作台名称，名称不超过 80 个汉字，目标不超过 1000 个汉字")
		}
		w.Name = strings.TrimSpace(w.Name)
		b := w.Brief
		if len(b.Samples) > 5 {
			return detailErr(c, 400, "最多 5 篇风格参考")
		}
		for _, sample := range b.Samples {
			if len([]rune(sample)) > 1200 {
				return detailErr(c, 400, "每篇最多 1200 字")
			}
		}
		if len(b.Style)+len(b.Audience)+len(b.Avoid) > 6000 || b.Hours < 0 || b.Hours > 24*365 || len(b.Groups) > 200 || len(b.SourceIDs) > 200 || len(b.Include)+len(b.Exclude)+len(b.Accounts) > 6000 || b.Posts < 0 || b.Articles < 0 || b.Videos < 0 || b.Posts > 10 || b.Articles > 10 || b.Videos > 10 || b.Total() > 10 {
			return detailErr(c, 400, "请检查筛选范围，单次最多 10 个选题")
		}
		if b.Weights != nil && !b.Weights.Valid() {
			return detailErr(c, 400, "评分权重需在 0 到 5 之间")
		}
		if w.DailyAt != "" {
			v, err := time.Parse("15:04", w.DailyAt)
			if err != nil || v.Format("15:04") != w.DailyAt {
				return detailErr(c, 400, "定时时间请填写 HH:MM，例如 08:30")
			}
		}
		saved, err := d.DB.SaveWorkspace(w)
		if err != nil {
			return detailErr(c, 409, "保存失败，请检查名称是否重复")
		}
		return c.JSON(200, saved)
	})
	api.POST("/workspaces/:id/drafts", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var req struct {
			Title    string              `json:"title"`
			Draft    string              `json:"draft"`
			TopicID  string              `json:"topic_id"`
			Format   string              `json:"format"`
			Platform string              `json:"platform"`
			Evidence []curation.Evidence `json:"evidence"`
		}
		_ = c.Bind(&req)
		format := strings.TrimSpace(req.Format)
		if format == "" {
			format = "article"
		}
		r := curation.Result{
			Format:   format,
			Platform: strings.TrimSpace(req.Platform),
			Title:    strings.TrimSpace(req.Title),
			Draft:    req.Draft,
			TopicID:  strings.TrimSpace(req.TopicID),
			Evidence: req.Evidence,
			Created:  time.Now(),
		}
		if err := d.DB.SaveWorkspaceResult(id, &r); err != nil {
			// If an old evidence item was pruned, retry saving the manual draft without stale evidence.
			if len(r.Evidence) > 0 {
				r.Evidence = nil
				err = d.DB.SaveWorkspaceResult(id, &r)
			}
			if err != nil {
				return detailErr(c, 409, "无法新建草稿")
			}
		}
		return c.JSON(200, r)
	})
	api.POST("/workspaces/:id/feedback", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var req struct {
			Day     string `json:"day"`
			TopicID string `json:"topic_id"`
			Verdict string `json:"verdict"`
		}
		if c.Bind(&req) != nil {
			return detailErr(c, 400, "无效评价参数")
		}
		if err := d.DB.SaveTopicFeedback(id, req.Day, req.TopicID, req.Verdict); err != nil {
			return detailErr(c, 400, "评价保存失败")
		}
		return c.NoContent(204)
	})
	api.POST("/workspaces/:id/sync", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.Request().Context(), scheduler.DefaultCatchupTimeout)
		defer cancel()
		var sum scheduler.CatchUpSummary
		if d.Scheduler != nil {
			sum = d.Scheduler.CatchUpWorkspace(ctx, id, time.Now())
		}
		board, err := workspace.Run(d.DB, id, "view", time.Now())
		if err != nil {
			return detailErr(c, 400, "工作台刷新失败")
		}
		if sum.Added > 0 {
			triggerAutoCluster(d, id)
		}
		return c.JSON(200, echo.Map{"sync": sum, "board": board})
	})
	api.POST("/workspaces/:id/edit", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var e curation.DraftEdit
		if c.Bind(&e) != nil {
			return detailErr(c, 400, "无效稿件")
		}
		r, err := d.DB.EditDraft(id, e)
		if err != nil {
			return detailErr(c, 409, err.Error())
		}
		return c.JSON(200, r)
	})
	api.POST("/workspaces/:id/run", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		trigger := "manual"
		if c.QueryParam("view") == "1" {
			trigger = "view"
		}
		board, err := workspace.Run(d.DB, id, trigger, time.Now())
		if err != nil {
			return detailErr(c, 400, "工作台刷新失败，请确认绑定的频道仍然可用")
		}
		return c.JSON(200, board)
	})
	api.GET("/workspaces/:id/activity", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		return c.JSON(200, workspace.DefaultActivity().Snapshot(id))
	})
	api.POST("/workspaces/:id/collect", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		if d.Scraper == nil {
			return detailErr(c, 503, "采集器不可用")
		}
		included, _, err := d.DB.WorkspaceSources(id)
		if err != nil {
			return detailErr(c, 400, "无法读取工作台数据源")
		}
		var req struct {
			SourceIDs []string `json:"source_ids"`
		}
		_ = c.Bind(&req)
		filterSet := map[string]bool{}
		for _, sid := range req.SourceIDs {
			if strings.TrimSpace(sid) != "" {
				filterSet[sid] = true
			}
		}
		var targets []curation.WorkspaceSourceStatus
		for _, s := range included {
			if !s.Enabled {
				continue
			}
			if len(filterSet) > 0 && !filterSet[s.ID] {
				continue
			}
			targets = append(targets, s)
		}
		totalEnabled := len(targets)
		sort.SliceStable(targets, func(i, j int) bool {
			ti, tj := targets[i].LastFetchedAt, targets[j].LastFetchedAt
			if ti == nil || ti.IsZero() {
				return tj != nil && !tj.IsZero()
			}
			if tj == nil || tj.IsZero() {
				return false
			}
			return ti.Before(*tj)
		})
		const maxManualCollect = 25
		truncatedBatch := false
		if len(targets) > maxManualCollect {
			targets = targets[:maxManualCollect]
			truncatedBatch = true
		}
		tracker := workspace.DefaultActivity()
		taskID := tracker.Start(id, "collect", "工作台搜集", fmt.Sprintf("准备搜集 %d 个已启用数据源…", len(targets)), len(targets))
		if taskID == 0 {
			return detailErr(c, 409, "当前工作台有任务正在执行，请稍后再试")
		}
		ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Minute)
		defer cancel()

		results := make([]curation.CollectSourceResult, len(targets))
		sem := make(chan struct{}, 4)
		var completed atomic.Int64
		var wg sync.WaitGroup
		for i, st := range targets {
			wg.Add(1)
			go func(idx int, st curation.WorkspaceSourceStatus) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-sem }()

				tracker.Update(id, taskID, int(completed.Load()), len(targets), fmt.Sprintf("正在搜集 (%d/%d)：%s", completed.Load()+1, len(targets), st.Name))
				res := curation.CollectSourceResult{SourceID: st.ID, Name: st.Name, Type: st.Type}
				src, err := d.DB.GetSource(st.ID)
				if err != nil || src == nil {
					res.Status = "error"
					res.Error = "数据源不存在"
					results[idx] = res
					completed.Add(1)
					tracker.Log(id, taskID, "error", "✗ %s：数据源不存在", st.Name)
					return
				}
				const maxMonidPolls = 3
				for attempt := 0; attempt <= maxMonidPolls; attempt++ {
					added, logID, runErr := d.Scraper.RunSource(ctx, *src, "manual")
					if runErr != nil {
						res.Status = "error"
						res.Error = runErr.Error()
						break
					}
					res.Added += added
					pending := false
					if l, lerr := d.DB.GetFetchLog(logID); lerr == nil && l != nil {
						res.Status = l.Status
						res.Updated += l.ItemsUpdated
						res.Summary = l.Summary
						if l.ErrorMessage != "" {
							res.Error = l.ErrorMessage
						}
						if src.Type == "monid" && l.Status == "pending" {
							pending = true
							res.Summary = "仍在采集，下次搜集将继续查询"
						}
					} else {
						res.Status = "success"
					}
					if !pending || attempt == maxMonidPolls {
						break
					}
					tracker.Log(id, taskID, "info", "⏳ %s：Monid 异步采集中，等待第 %d/%d 次轮询…", st.Name, attempt+1, maxMonidPolls)
					tracker.Update(id, taskID, int(completed.Load()), len(targets), fmt.Sprintf("%s 异步采集中（等待 %d/%d）…", st.Name, attempt+1, maxMonidPolls))
					select {
					case <-ctx.Done():
						return
					case <-time.After(3500 * time.Millisecond):
					}
				}
				results[idx] = res
				done := int(completed.Add(1))
				if res.Status == "pending" {
					tracker.Log(id, taskID, "warn", "%s：%s", st.Name, res.Summary)
				} else if res.Error != "" || res.Status == "error" {
					tracker.Log(id, taskID, "error", "✗ %s：%s", st.Name, firstNonEmpty(res.Error, res.Summary, "采集失败"))
				} else {
					tracker.Log(id, taskID, "ok", "✓ %s：新增 %d 条，更新 %d 条", st.Name, res.Added, res.Updated)
				}
				tracker.Update(id, taskID, done, len(targets), fmt.Sprintf("已完成 %d/%d 个数据源", done, len(targets)))
			}(i, st)
		}
		wg.Wait()
		if ctx.Err() != nil {
			tracker.Finish(id, taskID, "", "搜集超时或取消")
			return detailErr(c, 408, "搜集超时或取消，请重新刷新榜单")
		}

		tracker.Update(id, taskID, len(targets), len(targets), "正在刷新工作台榜单与增速…")
		board, err := workspace.Run(d.DB, id, "manual", time.Now())
		if err != nil {
			tracker.Finish(id, taskID, "", "采集完成，但工作台刷新失败")
			return detailErr(c, 400, "采集完成，但工作台刷新失败")
		}
		added, updated, failed, pending := 0, 0, 0, 0
		for _, r := range results {
			if r.Status == "pending" {
				pending++
			}
			added += r.Added
			updated += r.Updated
			if r.Error != "" || r.Status == "error" {
				failed++
			}
		}
		summary := fmt.Sprintf("搜集完成：%d 个数据源 · 新增 %d 条 · 更新 %d 条 · 当前入选 %d 条", len(results), added, updated, len(board.Items))
		if truncatedBatch {
			summary += fmt.Sprintf("（共 %d 个启用源，已优先采集最久未更新的 %d 个）", totalEnabled, maxManualCollect)
		}
		if pending > 0 {
			summary += fmt.Sprintf(" · %d 个仍在采集，下次搜集续查", pending)
		}
		if failed > 0 {
			summary += fmt.Sprintf(" · %d 个失败", failed)
		}
		tracker.Finish(id, taskID, summary, "")
		if added > 0 || board.ClusteredCount < len(board.Items)/2 {
			triggerAutoCluster(d, id)
		}
		return c.JSON(200, curation.WorkspaceCollectResponse{Results: results, Board: board})
	})
	api.POST("/workspaces/:id/cluster", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		if d.AIEngine == nil {
			return detailErr(c, 503, "请先配置 AI 模型")
		}
		items, err := d.DB.WorkspaceMaterials(id)
		if err != nil {
			return detailErr(c, 400, "无法读取工作台素材")
		}
		cached := 0
		var uncached []curation.Evidence
		for _, it := range items {
			if strings.TrimSpace(it.EventKey) != "" {
				cached++
			} else if len(uncached) < 60 {
				uncached = append(uncached, curation.Evidence{ID: it.ID, Title: it.Title, URL: it.URL, Source: it.OriginSource})
			}
		}
		tracker := workspace.DefaultActivity()
		beforeTopics := len(workspace.Rank(items, time.Now()))
		cfg := d.AIEngine.Settings()
		modelName := firstNonEmpty(cfg.InterpretationModel, cfg.Model, "默认 AI 模型")
		taskID := tracker.Start(id, "cluster", "AI 跨语言语义归类", fmt.Sprintf("已缓存 %d/%d 条，本次发送 %d 条给 %s…", cached, len(items), len(uncached), modelName), len(uncached))
		if taskID == 0 {
			return detailErr(c, 409, "当前工作台有任务正在执行，请稍后再试")
		}
		clustered := 0
		if len(uncached) > 0 {
			// Topic labeling may run a second, small alias-normalization call.
			ctx, cancel := context.WithTimeout(c.Request().Context(), 5*time.Minute)
			defer cancel()
			tracker.Log(id, taskID, "info", "调用模型 %s 提取 %d 条素材的标准化事件键…", modelName, len(uncached))
			keys, err := d.AIEngine.ClusterWorkspaceItems(ctx, uncached)
			if err != nil {
				tracker.Finish(id, taskID, "", err.Error())
				return detailErr(c, 422, err.Error())
			}
			tracker.Update(id, taskID, len(keys), len(uncached), fmt.Sprintf("模型已返回 %d 条归类键，正在写入本地缓存…", len(keys)))
			if err := d.DB.SaveTopicKeys(keys); err != nil {
				tracker.Finish(id, taskID, "", "保存聚类结果失败")
				return detailErr(c, 500, "保存聚类结果失败")
			}
			clustered = len(keys)
			tracker.Log(id, taskID, "ok", "已写入本地缓存 %d 条（后续刷新将直接复用缓存）", clustered)
		} else {
			tracker.Log(id, taskID, "info", "当前 %d 条素材均已有本地归类缓存，无需调用 AI", len(items))
		}
		tracker.Update(id, taskID, len(uncached), len(uncached), "正在重新聚合工作台话题…")
		board, err := workspace.Run(d.DB, id, "view", time.Now())
		if err != nil {
			tracker.Finish(id, taskID, "", "刷新工作台失败")
			return detailErr(c, 400, "刷新工作台失败")
		}
		afterTopics := 0
		if len(board.Runs) > 0 {
			afterTopics = len(board.Runs[0].Groups)
		}
		summary := fmt.Sprintf("AI 归类完成：新缓存 %d 条（总缓存 %d/%d）· 话题 %d → %d", clustered, board.ClusteredCount, len(board.Items), beforeTopics, afterTopics)
		remaining := len(board.Items) - board.ClusteredCount
		if remaining > 0 {
			summary += fmt.Sprintf(" · 还有 %d 条待归类", remaining)
		}
		tracker.Finish(id, taskID, summary, "")
		return c.JSON(200, map[string]any{
			"clustered":       clustered,
			"remaining":       remaining,
			"total":           len(board.Items),
			"clustered_total": board.ClusteredCount,
			"topics":          afterTopics,
			"board":           board,
		})
	})
	api.POST("/workspaces/:id/state", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var u curation.TopicUpdate
		if c.Bind(&u) != nil {
			return detailErr(c, 400, "无效状态")
		}
		items, err := d.DB.WorkspaceMaterials(id)
		if err != nil {
			return detailErr(c, 400, "工作台不可用")
		}
		valid := map[int64]bool{}
		for _, it := range items {
			valid[it.ID] = true
		}
		if boards, berr := d.DB.DailyBoards(id); berr == nil {
			for _, b := range boards {
				for _, p := range b.Picks {
					for _, pid := range p.ItemIDs {
						valid[pid] = true
					}
				}
			}
		}
		for _, key := range u.IDs {
			if !valid[key] {
				return detailErr(c, 409, "素材已变化，请刷新")
			}
		}
		if err = d.DB.MarkWorkspaceTopic(id, u); err != nil {
			return detailErr(c, 400, "状态保存失败")
		}
		return c.NoContent(204)
	})
	api.GET("/workspaces/:id/materials", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		items, err := d.DB.WorkspaceMaterials(id)
		if err != nil {
			return detailErr(c, 400, "素材读取失败，请检查工作台绑定的频道是否仍然存在")
		}
		return c.JSON(200, items)
	})
	api.GET("/workspaces/:id/selection-audit", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		audit, err := d.DB.WorkspaceSelectionAudit(id, time.Now())
		if err != nil {
			return detailErr(c, 400, "无法读取入选说明，请确认工作台可用")
		}
		return c.JSON(200, audit)
	})
	api.POST("/workspaces/:id/items/override", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var req struct {
			ItemID int64  `json:"item_id"`
			Action string `json:"action"`
		}
		if c.Bind(&req) != nil || req.ItemID <= 0 {
			return detailErr(c, 400, "无效的素材操作")
		}
		switch req.Action {
		case "", "clear", "include", "mute":
		default:
			return detailErr(c, 400, "无效的素材操作")
		}
		action := req.Action
		if action == "clear" {
			action = ""
		}
		if err := d.DB.SetWorkspaceItemOverride(id, req.ItemID, action); err != nil {
			return detailErr(c, 409, "保存失败，素材可能已被清理")
		}
		return c.NoContent(204)
	})
	api.POST("/workspaces/:id/topics/group", func(c echo.Context) error {
		id, err := paramInt64(c)
		if err != nil {
			return err
		}
		var req struct {
			Action  string  `json:"action"`
			ItemIDs []int64 `json:"item_ids"`
		}
		if c.Bind(&req) != nil || len(req.ItemIDs) == 0 || len(req.ItemIDs) > 200 {
			return detailErr(c, 400, "无效的话题操作")
		}
		var groupKey string
		switch req.Action {
		case "split":
			if len(req.ItemIDs) != 1 {
				return detailErr(c, 400, "拆出话题只能选择一条素材")
			}
			groupKey = fmt.Sprintf("manual:split:%d", req.ItemIDs[0])
		case "merge":
			if len(req.ItemIDs) < 2 {
				return detailErr(c, 400, "合并话题至少需要两条素材")
			}
			minID := req.ItemIDs[0]
			for _, iid := range req.ItemIDs[1:] {
				if iid < minID {
					minID = iid
				}
			}
			groupKey = fmt.Sprintf("manual:merge:%d", minID)
		case "reset":
			groupKey = ""
		default:
			return detailErr(c, 400, "无效的话题操作")
		}
		if err := d.DB.SetWorkspaceTopicGroup(id, req.ItemIDs, groupKey); err != nil {
			return detailErr(c, 409, "保存失败，素材可能已被清理")
		}
		board, err := workspace.Run(d.DB, id, "view", time.Now())
		if err != nil {
			return detailErr(c, 400, "刷新工作台失败")
		}
		return c.JSON(200, board)
	})
	api.GET("/workspaces/:id/results", func(c echo.Context) error {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil {
			return detailErr(c, 400, "无效工作台")
		}
		list, err := d.DB.WorkspaceResults(id)
		if err == nil {
			err = d.DB.AttachPublicationStats(list)
		}
		if err != nil {
			return detailErr(c, 500, "无法读取成果")
		}
		return c.JSON(200, list)
	})
	api.POST("/workspaces/generate", func(c echo.Context) error {
		var g curation.Generation
		if c.Bind(&g) != nil {
			return detailErr(c, 400, "无效请求")
		}
		if d.AIEngine == nil {
			return detailErr(c, 503, "请先配置 AI 模型")
		}
		list, err := d.DB.Workspaces()
		if err != nil {
			return detailErr(c, 500, "无法读取工作台")
		}
		for _, w := range list {
			if w.ID != g.WorkspaceID || w.Archived {
				continue
			}
			materials, err := d.DB.WorkspaceMaterials(w.ID)
			if err != nil {
				return detailErr(c, 409, "工作台素材不可用")
			}
			allowed := map[int64]bool{}
			for _, it := range materials {
				allowed[it.ID] = true
			}
			for _, id := range g.ItemIDs {
				if !allowed[id] {
					return detailErr(c, 409, "素材已不在工作台中，请刷新后重试")
				}
			}
			ctx, cancel := context.WithTimeout(c.Request().Context(), 4*time.Minute)
			defer cancel()
			tracker := workspace.DefaultActivity()
			cfg := d.AIEngine.Settings()
			modelName := firstNonEmpty(cfg.InterpretationModel, cfg.Model, "默认 AI 模型")
			kindLabel := map[string]string{
				"ideas":   "生成选题清单",
				"post":    "撰写短帖",
				"article": "撰写长文",
				"script":  "撰写视频脚本",
				"outline": "生成长文大纲",
				"chat":    "工作台 AI 讨论",
				"needs":   "提取评论需求",
			}[g.Format]
			if kindLabel == "" {
				kindLabel = "AI 生成"
			}
			taskID := tracker.Start(w.ID, g.Format, kindLabel, fmt.Sprintf("正在发送 %d 条素材给 %s…", len(g.ItemIDs), modelName), len(g.ItemIDs))
			if taskID == 0 {
				return detailErr(c, 409, "当前工作台有任务正在执行，请稍后再试")
			}
			r, err := d.AIEngine.GenerateWorkspace(ctx, w, g)
			if err != nil {
				tracker.Finish(w.ID, taskID, "", err.Error())
				return detailErr(c, 422, err.Error())
			}
			if err = d.DB.SaveWorkspaceResult(w.ID, &r); err != nil {
				tracker.Finish(w.ID, taskID, "", "保存成果失败")
				return detailErr(c, 500, "保存成果失败，请刷新后重试")
			}
			summary := fmt.Sprintf("%s完成：%s（模型 %s · 引用 %d 条）", kindLabel, r.Title, firstNonEmpty(r.Model, modelName), len(r.Evidence))
			tracker.Finish(w.ID, taskID, summary, "")
			return c.JSON(200, r)
		}
		return detailErr(c, 404, "工作台不存在或已归档")
	})
	api.POST("/workspaces/:id/rewrite", func(c echo.Context) error {
		wsID, err := paramInt64(c)
		if err != nil {
			return err
		}
		var req curation.RewriteRequest
		if c.Bind(&req) != nil || req.ID <= 0 {
			return detailErr(c, 400, "无效的改写请求")
		}
		if d.AIEngine == nil {
			return detailErr(c, 503, "请先配置 AI 模型")
		}
		list, err := d.DB.Workspaces()
		if err != nil {
			return detailErr(c, 500, "无法读取工作台")
		}
		var ws *curation.Workspace
		for i := range list {
			if list[i].ID == wsID && !list[i].Archived {
				ws = &list[i]
				break
			}
		}
		if ws == nil {
			return detailErr(c, 404, "工作台不存在或已归档")
		}
		results, err := d.DB.WorkspaceResults(wsID)
		if err != nil {
			return detailErr(c, 500, "无法读取草稿")
		}
		var current *curation.Result
		for i := range results {
			if results[i].ID == req.ID {
				current = &results[i]
				break
			}
		}
		if current == nil || !current.IsDraft() || current.Trashed {
			return detailErr(c, 404, "草稿不存在或已删除")
		}
		if current.Revision != req.Revision {
			return detailErr(c, 409, "稿件已更新，请先保存或重新载入")
		}
		ctx, cancel := context.WithTimeout(c.Request().Context(), 3*time.Minute)
		defer cancel()
		tracker := workspace.DefaultActivity()
		cfg := d.AIEngine.Settings()
		modelName := firstNonEmpty(cfg.InterpretationModel, cfg.Model, "默认 AI 模型")
		taskID := tracker.Start(wsID, "rewrite", "AI 改写草稿", fmt.Sprintf("正在调用 %s 改写草稿…", modelName), 1)
		if taskID == 0 {
			return detailErr(c, 409, "当前工作台有任务正在执行，请稍后再试")
		}
		rewritten, err := d.AIEngine.RewriteWorkspaceDraft(ctx, *ws, *current, req)
		if err != nil {
			tracker.Finish(wsID, taskID, "", err.Error())
			return detailErr(c, 422, err.Error())
		}
		checks := rewritten.Checks
		if checks == nil {
			checks = []string{}
		}
		titleOpts := rewritten.TitleOptions
		if titleOpts == nil {
			titleOpts = []string{}
		}
		sentenceRefs := rewritten.SentenceRefs
		if sentenceRefs == nil {
			sentenceRefs = []curation.SentenceRef{}
		}
		saved, err := d.DB.EditDraft(wsID, curation.DraftEdit{
			ID:           current.ID,
			Revision:     current.Revision,
			Title:        rewritten.Title,
			Draft:        rewritten.Draft,
			Link:         current.Link,
			Platform:     rewritten.Platform,
			Format:       rewritten.Format,
			TitleOptions: titleOpts,
			Checks:       checks,
			SentenceRefs: sentenceRefs,
		})
		if err != nil {
			tracker.Finish(wsID, taskID, "", err.Error())
			return detailErr(c, 409, err.Error())
		}
		tracker.Finish(wsID, taskID, fmt.Sprintf("改写完成：%s（%s）", saved.Title, saved.Platform), "")
		return c.JSON(200, saved)
	})
	api.GET("/workspaces/:id/templates", func(c echo.Context) error {
		wsID, err := paramInt64(c)
		if err != nil {
			return err
		}
		list, err := d.DB.WorkspaceTemplates(wsID)
		if err != nil {
			return detailErr(c, 500, "无法读取模板")
		}
		return c.JSON(200, list)
	})
	api.POST("/workspaces/:id/templates/extract", func(c echo.Context) error {
		wsID, err := paramInt64(c)
		if err != nil {
			return err
		}
		if d.AIEngine == nil {
			return detailErr(c, 503, "请先配置 AI 模型")
		}
		var req struct {
			ItemID    int64  `json:"item_id"`
			Title     string `json:"title"`
			Content   string `json:"content"`
			SourceURL string `json:"source_url"`
			Platform  string `json:"platform"`
			Format    string `json:"format"`
		}
		if c.Bind(&req) != nil {
			return detailErr(c, 400, "无效的拆解请求")
		}
		var it *item.ScrapedItem
		if req.ItemID > 0 {
			loaded, err := d.DB.GetScrapedItem(req.ItemID)
			if err != nil || loaded == nil {
				return detailErr(c, 404, "素材不存在")
			}
			it = loaded
		}
		ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Minute)
		defer cancel()
		tpl, err := d.AIEngine.ExtractPostTemplate(ctx, it, req.Title, req.Content, req.SourceURL, req.Platform, req.Format)
		if err != nil {
			return detailErr(c, 422, err.Error())
		}
		tpl.WorkspaceID = wsID
		saved, err := d.DB.SaveWorkspaceTemplate(tpl)
		if err != nil {
			return detailErr(c, 500, "保存模板失败")
		}
		return c.JSON(200, saved)
	})
	api.DELETE("/workspaces/:id/templates/:tplId", func(c echo.Context) error {
		wsID, err := paramInt64(c)
		if err != nil {
			return err
		}
		tplID := strings.TrimSpace(c.Param("tplId"))
		if err := d.DB.DeleteWorkspaceTemplate(wsID, tplID); err != nil {
			return detailErr(c, 400, err.Error())
		}
		return c.NoContent(204)
	})
	api.GET("/workspaces/:id/drafts/:draftId/cards", func(c echo.Context) error {
		return renderWorkspaceCardsPage(c, d)
	})
}

var (
	autoClusterMu      sync.Mutex
	autoClusterRunning = map[int64]bool{}
)

// triggerAutoCluster runs a best-effort background AI clustering pass (up to
// two batches of 60 newest unclustered items) so cross-lingual and
// cross-platform topics merge automatically without manual Ops clicks or
// blocking foreground generate/rewrite/collect actions.
func triggerAutoCluster(d Dependencies, wsID int64) {
	if d.AIEngine == nil || d.DB == nil {
		return
	}
	if !d.AIEngine.Settings().Enabled {
		return
	}
	autoClusterMu.Lock()
	if autoClusterRunning[wsID] {
		autoClusterMu.Unlock()
		return
	}
	autoClusterRunning[wsID] = true
	autoClusterMu.Unlock()
	go func() {
		defer func() {
			autoClusterMu.Lock()
			delete(autoClusterRunning, wsID)
			autoClusterMu.Unlock()
		}()
		items, err := d.DB.WorkspaceMaterials(wsID)
		if err != nil || len(items) == 0 {
			return
		}
		var uncached []curation.Evidence
		for _, it := range items {
			if strings.TrimSpace(it.EventKey) == "" {
				uncached = append(uncached, curation.Evidence{ID: it.ID, Title: it.Title, URL: it.URL, Source: it.OriginSource})
				if len(uncached) >= 120 {
					break
				}
			}
		}
		if len(uncached) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		for start := 0; start < len(uncached); start += 60 {
			end := min(start+60, len(uncached))
			keys, err := d.AIEngine.ClusterWorkspaceItems(ctx, uncached[start:end])
			if err != nil {
				return
			}
			if len(keys) > 0 {
				_ = d.DB.SaveTopicKeys(keys)
			}
		}
	}()
}
