package httpiface

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"go-server/internal/domain/curation"
)

type cardStudioPayload struct {
	WorkspaceID   int64                `json:"workspaceId"`
	WorkspaceName string               `json:"workspaceName"`
	DraftID       int64                `json:"draftId"`
	Revision      int64                `json:"revision"`
	Title         string               `json:"title"`
	Platform      string               `json:"platform"`
	Format        string               `json:"format"`
	Link          string               `json:"link"`
	Cards         []curation.DraftCard `json:"cards"`
}

func renderWorkspaceCardsPage(c echo.Context, d Dependencies) error {
	wsID, err := paramInt64(c)
	if err != nil {
		return err
	}
	draftID, err := strconv.ParseInt(c.Param("draftId"), 10, 64)
	if err != nil || draftID <= 0 {
		return detailErr(c, 400, "无效的草稿 ID")
	}
	wsList, err := d.DB.Workspaces()
	if err != nil {
		return detailErr(c, 500, "无法读取工作台")
	}
	wsName := "Grabby"
	for _, w := range wsList {
		if w.ID == wsID {
			wsName = w.Name
			break
		}
	}
	results, err := d.DB.WorkspaceResults(wsID)
	if err != nil {
		return detailErr(c, 500, "无法读取草稿")
	}
	var draft *curation.Result
	for i := range results {
		if results[i].ID == draftID {
			draft = &results[i]
			break
		}
	}
	if draft == nil {
		return detailErr(c, 404, "草稿不存在")
	}
	platform := strings.TrimSpace(draft.Platform)
	if platform == "" {
		platform = "小红书"
	}
	format := strings.TrimSpace(draft.Format)
	if format == "" {
		format = "post"
	}
	cards := curation.SplitDraftCards(draft.Title, draft.Draft, platform, format)
	payload := cardStudioPayload{
		WorkspaceID:   wsID,
		WorkspaceName: wsName,
		DraftID:       draft.ID,
		Revision:      draft.Revision,
		Title:         draft.Title,
		Platform:      platform,
		Format:        format,
		Link:          draft.Link,
		Cards:         cards,
	}
	rawJSON, _ := json.Marshal(payload)
	// Prevent accidental </script> termination inside embedded JSON.
	safeJSON := strings.ReplaceAll(string(rawJSON), "</", `<\/`)

	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	return cardStudioTmpl.Execute(c.Response().Writer, struct {
		Title   string
		Payload template.JS
	}{
		Title:   draft.Title,
		Payload: template.JS(safeJSON),
	})
}

//go:embed workspace_cards.html
var cardStudioHTML string

var cardStudioTmpl = template.Must(template.New("cards").Parse(cardStudioHTML))
