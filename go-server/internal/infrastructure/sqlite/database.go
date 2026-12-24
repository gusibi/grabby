package sqlite

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	glebarez "github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"go-server/internal/domain/ai"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

// Type aliases for domain types — keeps method signatures unchanged during migration.
type Source = source.Source
type SourceForm = source.SourceForm
type FetchLog = source.FetchLog
type FetchLogItem = source.FetchLogItem
type FetchTextResult = source.FetchTextResult
type ScrapedItem = item.ScrapedItem
type ScrapedItemWithAI = item.ScrapedItemWithAI
type ItemsFilter = item.ItemsFilter
type AIItemsFilter = item.AIItemsFilter
type SourceCount = item.SourceCount
type AIAnalysis = ai.AIAnalysis
type AIDailyReport = ai.AIDailyReport
type AICategoryStat = ai.AICategoryStat
type AISettings = ai.AISettings
type AIProviderProfile = ai.AIProviderProfile

// NormalizeAISettings delegates to the domain package implementation.
func NormalizeAISettings(settings AISettings) AISettings {
	return ai.NormalizeAISettings(settings)
}

type Database struct {
	// db is the single writer connection. Every write and transaction goes
	// through it so SQLite never has to arbitrate two writers.
	db *sql.DB
	// rdb is a small pool of read-only connections (WAL allows concurrent
	// readers). Repo reads use it so a slow query, export or stats scan never
	// blocks writes and never stalls the UI behind other reads.
	rdb *sql.DB
	// path is the on-disk database path (empty for in-memory databases).
	path string
	// gorm shares the writer pool for the GORM-managed tables.
	gorm *gorm.DB
}

const (
	// Writer pragmas: WAL + NORMAL is crash-safe for this local app and avoids
	// an fsync on every commit; cache stays moderate because the reader pool
	// has several connections.
	writerPragmas = "journal_mode(WAL)&busy_timeout(5000)&foreign_keys(ON)&synchronous(NORMAL)&cache_size(-16000)&mmap_size(134217728)&temp_store(MEMORY)&journal_size_limit(67108864)&wal_autocheckpoint(1000)"
	readerPragmas = "busy_timeout(5000)&foreign_keys(ON)&cache_size(-8000)&mmap_size(134217728)&temp_store(MEMORY)"
)

// sqliteDSN converts a plain file path into a SQLite URI carrying per-connection
// pragmas, which modernc.org/sqlite runs on every physical connection. A plain
// PRAGMA executed once is not enough for a pool: new connections would miss it.
func sqliteDSN(path, pragmas string) string {
	if strings.HasPrefix(path, "file:") {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		return path + sep + "_pragma=" + strings.ReplaceAll(pragmas, "&", "&_pragma=")
	}
	// SQLite file URIs need an absolute path: a relative one turns into a URI
	// authority ("file://grabby.db") which SQLite rejects while opening.
	absPath, err := filepath.Abs(path)
	if err == nil {
		path = absPath
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	u.RawQuery = "_pragma=" + strings.ReplaceAll(pragmas, "&", "&_pragma=")
	return u.String()
}

func isMemoryPath(path string) bool {
	return path == ":memory:" || strings.Contains(path, "mode=memory") || path == ""
}

func NewDatabase(dbPath string) (*Database, error) {
	memory := isMemoryPath(dbPath)
	writerDSN := dbPath
	if !memory && !strings.HasPrefix(dbPath, "file:") {
		writerDSN = sqliteDSN(dbPath, writerPragmas)
	} else if strings.HasPrefix(dbPath, "file:") {
		writerDSN = sqliteDSN(dbPath, writerPragmas)
	}
	db, err := sql.Open("sqlite", writerDSN)
	if err != nil {
		return nil, err
	}

	if memory {
		// In-memory databases are per-connection, so the reader pool must
		// reuse the single writer connection.
		if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to enable WAL mode: %w", err)
		}
		if _, err := db.Exec("PRAGMA busy_timeout=5000"); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to set busy_timeout: %w", err)
		}
		if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
	} else {
		// DSN pragmas apply to the first connection when migrations run.
		// A single writer connection guarantees write serialization.
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		if err := db.Ping(); err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to open database: %w", err)
		}
	}

	// GORM shares the writer *sql.DB connection pool so the new repos and the
	// existing hand-written SQL hit one sqlite file without extra write lock
	// contention. Silence GORM's own SQL logger; the app handles returned errors
	// via zap and does not want per-query / record-not-found noise on stdout.
	gormDB, err := gorm.Open(glebarez.Dialector{Conn: db}, &gorm.Config{
		Logger:  gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to open gorm: %w", err)
	}

	d := &Database{db: db, rdb: db, gorm: gormDB}
	if memory {
		d.path = ""
	} else {
		d.path = dbPath
	}
	if err := d.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migration failed: %w", err)
	}

	// AutoMigrate only the GORM-managed tables (extract cache + tweet archive +
	// reddit post archive + xiaohongshu note archive + models.dev catalog cache +
	// AI connections/models/routes/usage).
	if err := gormDB.AutoMigrate(
		&ExtractCache{}, &TweetRecord{}, &RedditPost{}, &XhsNote{}, &CaptureLog{}, &AICatalogSnapshot{},
		&AIConnectionRecord{}, &AIModelRecord{}, &AIRouteRecord{}, &AIUsageRecord{},
	); err != nil {
		db.Close()
		return nil, fmt.Errorf("gorm auto-migrate failed: %w", err)
	}

	if err := d.seedDefaultSources(); err != nil {
		db.Close()
		return nil, fmt.Errorf("seeding default sources failed: %w", err)
	}

	if !memory {
		rdb, err := sql.Open("sqlite", sqliteDSN(dbPath, readerPragmas))
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("failed to open reader pool: %w", err)
		}
		rdb.SetMaxOpenConns(8)
		rdb.SetMaxIdleConns(4)
		if err := rdb.Ping(); err != nil {
			rdb.Close()
			db.Close()
			return nil, fmt.Errorf("failed to open reader connection: %w", err)
		}
		d.rdb = rdb
	}

	return d, nil
}

func (d *Database) Close() error {
	if d.rdb != nil && d.rdb != d.db {
		_ = d.rdb.Close()
	}
	return d.db.Close()
}
