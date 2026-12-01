package httpiface

import (
	"archive/zip"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go-server/internal/application/backup"
	"go-server/internal/infrastructure/sqlite"

	"github.com/labstack/echo/v4"
)

// RegisterDataHandlers exposes the user's own data: a complete export and a
// reset that clears what was collected without touching the AI setup.
func RegisterDataHandlers(group *echo.Group, deps Dependencies) {
	group.GET("/data/export", handleDataExport(deps))
	group.POST("/data/wipe", handleDataWipe(deps))
}

const exportReadme = `Grabby 数据导出
================

这个压缩包包含：

- grabby.db   完整的 SQLite 数据库：内容库、AI 分析、日报、抓取日志与平台缓存。
- config.json AI 配置与订阅源定义（便于阅读与迁移）。

关于 API Key
------------
出于安全考虑，导出文件里的 API Key 已清空（数据库 ai_connections 表、settings 里的
ai_api_key / asr_api_key，以及 config.json）。恢复后请在「设置 → AI 模型」重新填写。

恢复
----
1. 退出 Grabby（菜单栏图标 → 退出，或系统托盘）；
2. 打开「设置 → 关于」里显示的数据目录；
3. 把压缩包里的 grabby.db 复制进去，覆盖原来的文件（建议先备份原文件）；
4. 重新启动 Grabby。

内容库也可以不恢复数据库，只用 config.json 在「设置 → 关于 → 导入配置备份」里
恢复 AI 配置与订阅源；已抓取内容不会随之导入。
`

func handleDataExport(deps Dependencies) echo.HandlerFunc {
	return func(c echo.Context) error {
		dir, err := os.MkdirTemp("", "grabby-export-*")
		if err != nil {
			return dataError(c, "无法创建临时目录: "+err.Error())
		}
		defer os.RemoveAll(dir)

		snapshot := filepath.Join(dir, "grabby.db")
		if err := deps.DB.SnapshotTo(snapshot); err != nil {
			return dataError(c, "无法生成数据库快照: "+err.Error())
		}
		if err := redactSnapshot(snapshot); err != nil {
			return dataError(c, "无法清理导出文件里的密钥: "+err.Error())
		}

		aiSettings, err := deps.DB.LoadAISettings(sqlite.AISettings{})
		if err != nil {
			return dataError(c, "无法读取 AI 配置: "+err.Error())
		}
		sources, err := deps.DB.GetSources()
		if err != nil {
			return dataError(c, "无法读取订阅源: "+err.Error())
		}
		doc := backup.Build(aiSettings, sources)
		redactDocument(&doc)
		configJSON, err := backup.Encode(doc)
		if err != nil {
			return dataError(c, "无法生成配置: "+err.Error())
		}

		name := fmt.Sprintf("grabby-export-%s.zip", time.Now().Format("20060102-150405"))
		res := c.Response()
		res.Header().Set(echo.HeaderContentType, "application/zip")
		res.Header().Set(echo.HeaderContentDisposition, fmt.Sprintf("attachment; filename=%q", name))

		zw := zip.NewWriter(res)
		if err := writeZipBytes(zw, "config.json", configJSON); err != nil {
			return err
		}
		if err := writeZipBytes(zw, "README.txt", []byte(exportReadme)); err != nil {
			return err
		}
		if err := writeZipFile(zw, "grabby.db", snapshot); err != nil {
			return err
		}
		return zw.Close()
	}
}

func handleDataWipe(deps Dependencies) echo.HandlerFunc {
	return func(c echo.Context) error {
		if err := deps.DB.WipeContent(); err != nil {
			return dataError(c, "无法清空数据: "+err.Error())
		}
		return c.JSON(200, map[string]any{"success": true})
	}
}

func dataError(c echo.Context, msg string) error {
	return c.JSON(500, map[string]any{"success": false, "error": msg})
}

// redactSnapshot clears the columns that hold provider credentials in the
// exported copy of the database, so a file shared for backup or diagnostics
// does not carry live keys.
func redactSnapshot(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	stmts := []string{
		"UPDATE ai_connections SET api_key = ''",
		"UPDATE settings SET value = '' WHERE key IN ('ai_api_key', 'asr_api_key')",
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			// A database from an older version may lack one of the tables;
			// only a statement that could not run against a present table
			// matters, and clearing is best-effort otherwise.
			if strings.Contains(err.Error(), "no such table") {
				continue
			}
			return err
		}
	}
	return nil
}

// redactDocument blanks the keys in the human-readable config copy.
func redactDocument(doc *backup.Document) {
	if doc.AI == nil {
		return
	}
	doc.AI.APIKey = ""
	doc.AI.ASRAPIKey = ""
	for i := range doc.AI.Profiles {
		doc.AI.Profiles[i].APIKey = ""
	}
}

func writeZipBytes(zw *zip.Writer, name string, body []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func writeZipFile(zw *zip.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}
