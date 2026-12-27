package mcpiface

import (
	"context"
	"encoding/json"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/zap"

	"go-server/internal/application/twitter"
	"go-server/internal/infrastructure/browserws"
	"go-server/internal/interfaces/dto"
)

// tweetsToJSON serializes parsed tweets as a pretty JSON string for the MCP
// client. Returns an error result if marshaling fails.
func tweetsToJSON(tweets []twitter.Tweet) (*mcp.CallToolResult, error) {
	b, err := json.MarshalIndent(tweets, "", "  ")
	if err != nil {
		return mcp.NewToolResultError("failed to encode tweets"), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}

// registerTwitterTools registers the intent-level X/Twitter tools. They run in
// the user's logged-in browser via the "intercept" primitive; see
// docs/browser-executor-plan.md §7.
func registerTwitterTools(mcpSvr *server.MCPServer, wm *browserws.WebSocketManager, logger *zap.Logger) {
	// twitter_search
	searchTool := mcp.NewTool("twitter_search",
		mcp.WithDescription("Search X/Twitter for tweets matching a query, using the user's logged-in browser. Returns structured tweets (text, author, time, engagement)."),
		mcp.WithString("query", mcp.Required(), mcp.Description("Search query")),
		mcp.WithNumber("limit", mcp.Description("Max tweets to return (default 40)")),
		mcp.WithString("browser", mcp.Description("Browser name to use (optional)")),
	)
	mcpSvr.AddTool(searchTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, err := dto.ParseArgs[dto.TwitterSearchParams](req.Params.Arguments)
		if err != nil {
			return mcp.NewToolResultError("invalid arguments"), nil
		}
		tweets, err := twitter.Search(ctx, wm, logger, p.Query, twitter.Options{Browser: p.Browser, Limit: p.Limit, FxEmbed: twitter.ConfiguredFxEmbed()})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return tweetsToJSON(tweets)
	})

	// twitter_timeline
	timelineTool := mcp.NewTool("twitter_timeline",
		mcp.WithDescription("Read the user's X/Twitter home timeline (requires being logged in). Returns structured tweets for picking what's worth reading."),
		mcp.WithString("kind", mcp.Description("\"for_you\" (default) or \"following\"")),
		mcp.WithNumber("limit", mcp.Description("Max tweets to return (default 40)")),
		mcp.WithString("browser", mcp.Description("Browser name to use (optional)")),
	)
	mcpSvr.AddTool(timelineTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, err := dto.ParseArgs[dto.TwitterTimelineParams](req.Params.Arguments)
		if err != nil {
			return mcp.NewToolResultError("invalid arguments"), nil
		}
		tweets, err := twitter.Timeline(ctx, wm, logger, p.Kind, twitter.Options{Browser: p.Browser, Limit: p.Limit, FxEmbed: twitter.ConfiguredFxEmbed()})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return tweetsToJSON(tweets)
	})

	// twitter_likes
	likesTool := mcp.NewTool("twitter_likes",
		mcp.WithDescription("Read the current logged-in user's liked tweets from x.com/i/history/likes (requires being logged in). Useful for syncing/archiving likes."),
		mcp.WithNumber("limit", mcp.Description("Max tweets to return (default 60)")),
		mcp.WithString("browser", mcp.Description("Browser name to use (optional)")),
	)
	mcpSvr.AddTool(likesTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, err := dto.ParseArgs[dto.TwitterLikesParams](req.Params.Arguments)
		if err != nil {
			return mcp.NewToolResultError("invalid arguments"), nil
		}
		tweets, err := twitter.Likes(ctx, wm, logger, twitter.Options{Browser: p.Browser, Limit: p.Limit, FxEmbed: twitter.ConfiguredFxEmbed()})
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return tweetsToJSON(tweets)
	})
}
