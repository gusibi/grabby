package httpiface

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	appcur "go-server/internal/application/curation"
	domaincur "go-server/internal/domain/curation"
	"go-server/internal/domain/item"
)

type curationHandlers struct {
	deps Dependencies
}

// RegisterCurationHandlers registers custom feeds, curation rules, user
// interest profile, feedback, batch-read, source health, and story clustering.
func RegisterCurationHandlers(openAPI, api *echo.Group, deps Dependencies) {
	h := &curationHandlers{deps: deps}
	registerWorkspaces(api, deps)

	// Custom feeds (channels)
	api.GET("/custom-feeds", h.listCustomFeeds)
	api.POST("/custom-feeds", h.saveCustomFeed)
	api.DELETE("/custom-feeds/:id", h.deleteCustomFeed)

	// Deterministic curation rules
	api.GET("/curation/rules", h.listRules)
	api.POST("/curation/rules", h.createRule)
	api.PUT("/curation/rules/:id", h.updateRule)
	api.DELETE("/curation/rules/:id", h.deleteRule)

	// User interest profile
	api.GET("/curation/profile", h.getProfile)
	api.PUT("/curation/profile", h.saveProfile)

	// Explicit feedback loop
	api.POST("/items/:id/feedback", h.submitFeedback)
	api.GET("/curation/feedback", h.listFeedback)

	// Batch read & source health & cross-source clustering
	api.POST("/items/mark-read-batch", h.markReadBatch)
	api.GET("/sources/unhealthy", h.listUnhealthySources)
	openAPI.GET("/items/clusters", h.listClusters)
	api.GET("/items/clusters", h.listClusters)
}

func (h *curationHandlers) listCustomFeeds(c echo.Context) error {
	feeds, err := h.deps.DB.ListCustomFeeds()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, feeds)
}

func (h *curationHandlers) saveCustomFeed(c echo.Context) error {
	var body domaincur.CustomFeed
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	if strings.TrimSpace(body.Name) == "" {
		return detailErr(c, http.StatusBadRequest, "Feed name is required")
	}
	if strings.TrimSpace(body.ID) == "" {
		body.ID = "feed-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	saved, err := h.deps.DB.UpsertCustomFeed(body)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, saved)
}

func (h *curationHandlers) deleteCustomFeed(c echo.Context) error {
	id := c.Param("id")
	if err := h.deps.DB.DeleteCustomFeed(id); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *curationHandlers) listRules(c echo.Context) error {
	rules, err := h.deps.DB.ListCurationRules()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, rules)
}

func (h *curationHandlers) createRule(c echo.Context) error {
	var body domaincur.CurationRule
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	if !body.Enabled && body.ID == 0 {
		body.Enabled = true
	}
	created, err := h.deps.DB.CreateCurationRule(body)
	if err != nil {
		return detailErr(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, created)
}

func (h *curationHandlers) updateRule(c echo.Context) error {
	id, err := paramInt64(c)
	if err != nil {
		return err
	}
	var body domaincur.CurationRule
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	body.ID = id
	if err := h.deps.DB.UpdateCurationRule(body); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, body)
}

func (h *curationHandlers) deleteRule(c echo.Context) error {
	id, err := paramInt64(c)
	if err != nil {
		return err
	}
	if err := h.deps.DB.DeleteCurationRule(id); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true})
}

func (h *curationHandlers) getProfile(c echo.Context) error {
	p, err := h.deps.DB.GetUserInterestProfile()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, p)
}

func (h *curationHandlers) saveProfile(c echo.Context) error {
	var p domaincur.UserInterestProfile
	if err := c.Bind(&p); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	if err := h.deps.DB.SaveUserInterestProfile(p); err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, p)
}

func (h *curationHandlers) submitFeedback(c echo.Context) error {
	itemID, err := paramInt64(c)
	if err != nil {
		return err
	}
	var body struct {
		Action      string `json:"action"` // like, dislike, mute_keyword, mute_source
		TargetValue string `json:"target_value"`
	}
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action == "" {
		return detailErr(c, http.StatusBadRequest, "action is required")
	}

	saved, err := h.deps.DB.InsertUserFeedback(domaincur.UserFeedback{
		ItemID:      itemID,
		Action:      action,
		TargetValue: strings.TrimSpace(body.TargetValue),
	})
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}

	// Side effects that make feedback immediately felt in the stream:
	switch action {
	case "dislike":
		_ = h.deps.DB.SetItemMuted(itemID, true)
	case "undo_dislike":
		_ = h.deps.DB.SetItemMuted(itemID, false)
		_ = h.deps.DB.DeleteUserFeedback(itemID, "dislike")
	case "mute_source":
		_ = h.deps.DB.SetItemMuted(itemID, true)
		if it, err := h.deps.DB.GetScrapedItem(itemID); err == nil && it != nil && it.SourceID != "" {
			_, _ = h.deps.DB.CreateCurationRule(domaincur.CurationRule{
				Name:       "Mute source: " + it.OriginSource,
				Enabled:    true,
				MatchType:  "source_id",
				MatchValue: it.SourceID,
				Action:     "mute",
			})
		}
	case "mute_keyword":
		_ = h.deps.DB.SetItemMuted(itemID, true)
		if kw := strings.TrimSpace(body.TargetValue); kw != "" {
			_, _ = h.deps.DB.CreateCurationRule(domaincur.CurationRule{
				Name:       "Mute keyword: " + kw,
				Enabled:    true,
				MatchType:  "keyword",
				MatchValue: kw,
				Action:     "mute",
			})
		}
	}

	return c.JSON(http.StatusOK, saved)
}

func (h *curationHandlers) listFeedback(c echo.Context) error {
	limit := 30
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil && l > 0 {
		limit = l
	}
	list, err := h.deps.DB.ListRecentFeedback(limit)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, list)
}

func (h *curationHandlers) markReadBatch(c echo.Context) error {
	var body struct {
		item.SubscriptionScope
		SourceID       string  `json:"source_id"`
		SourceCategory string  `json:"source_category"`
		Since          string  `json:"since"`
		ItemIDs        []int64 `json:"item_ids"`
		Read           *bool   `json:"read"`
	}
	if err := c.Bind(&body); err != nil {
		return detailErr(c, http.StatusBadRequest, "Invalid body")
	}
	read := true
	if body.Read != nil {
		read = *body.Read
	}
	if len(body.ItemIDs) > 0 {
		if err := h.deps.DB.SetItemsReadStatus(body.ItemIDs, read); err != nil {
			return detailErr(c, http.StatusInternalServerError, err.Error())
		}
		ids := body.ItemIDs
		if !read {
			ids = nil // undo restores, it does not offer a second undo
		}
		return c.JSON(http.StatusOK, map[string]any{"success": true, "updated": len(body.ItemIDs), "ids": ids})
	}
	if !read {
		return detailErr(c, http.StatusBadRequest, "item_ids are required to mark unread")
	}
	var since time.Time
	if strings.TrimSpace(body.Since) != "" {
		if t, err := time.Parse(time.RFC3339, body.Since); err == nil {
			since = t
		}
	}
	ids, err := h.deps.DB.MarkItemsReadBatchIDs(body.SourceID, body.SourceCategory, since, body.SubscriptionScope)
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"success": true, "updated": len(ids), "ids": ids})
}

func (h *curationHandlers) listUnhealthySources(c echo.Context) error {
	list, err := h.deps.DB.ListUnhealthySources()
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, list)
}

func (h *curationHandlers) listClusters(c echo.Context) error {
	limit := 60
	if l, err := strconv.Atoi(c.QueryParam("limit")); err == nil && l > 0 {
		limit = l
	}
	scoreMin := 0
	if s, err := strconv.Atoi(c.QueryParam("score_min")); err == nil && s > 0 {
		scoreMin = s
	}
	var since time.Time
	if v := c.QueryParam("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t
		}
	}

	items, _, err := h.deps.DB.GetScrapedItemsWithAI(item.AIItemsFilter{
		AICategory:     c.QueryParam("ai_category"),
		SourceCategory: c.QueryParam("source_category"),
		SourceID:       c.QueryParam("source_id"),
		ContentType:    c.QueryParam("content_type"),
		ScoreMin:       scoreMin,
		Since:          since,
		Limit:          limit,
		OmitContent:    false,
	})
	if err != nil {
		return detailErr(c, http.StatusInternalServerError, err.Error())
	}
	clusters := appcur.ClusterItems(items)
	return c.JSON(http.StatusOK, map[string]any{"clusters": clusters, "total_items": len(items)})
}
