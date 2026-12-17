//go:build !desktop

package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"go-server/internal/bootstrap"
	"go-server/internal/config"
	"go-server/internal/interfaces/mcp"
	"go-server/internal/logging"
)

//go:embed all:web
var staticFS embed.FS

func main() {
	serveAPI := flag.Bool("api", config.GetEnvBool("GRABBY_SERVE_API", true), "serve the HTTP API service")
	serveMCP := flag.Bool("mcp", config.GetEnvBool("GRABBY_SERVE_MCP", true), "serve the MCP server")
	mcpStdio := flag.Bool("mcp-stdio", false, "run as a stdio MCP bridge to a running Grabby server")
	mcpURL := flag.String("mcp-url", "", "MCP endpoint for --mcp-stdio (default: auto-detect local Grabby)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// A stdio MCP client spawns this binary and talks JSON-RPC on stdin/stdout;
	// nothing else may be written to stdout in this mode.
	if *mcpStdio {
		token := os.Getenv("GRABBY_API_TOKEN")
		if token == "" {
			token = os.Getenv("GRABBY_ADMIN_KEY")
		}
		if err := mcpiface.RunStdioBridge(ctx, *mcpURL, token, log.New(os.Stderr, "grabby-mcp: ", log.LstdFlags)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if !*serveAPI && !*serveMCP {
		fmt.Fprintln(os.Stderr, "at least one of --api or --mcp must be enabled")
		os.Exit(2)
	}

	settings := config.GetSettings()
	settings.SetServeAPI(*serveAPI)
	settings.SetServeMCP(*serveMCP)
	logger := logging.GetLogger()
	defer logging.SyncLogger()

	app, err := bootstrap.NewApp(settings, logger, staticFS)
	if err != nil {
		logger.Fatal("Failed to initialize app", zap.Error(err))
	}
	if err := app.Run(ctx); err != nil {
		logger.Fatal("Server stopped with error", zap.Error(err))
	}
}
