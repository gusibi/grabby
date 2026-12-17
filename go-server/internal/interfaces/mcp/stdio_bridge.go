package mcpiface

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// stdioBridgeVersion is the version reported by the local stdio proxy.
const stdioBridgeVersion = "1.0.0"

// ParseStdioArgs inspects process arguments for the desktop app's --mcp-stdio
// mode. The desktop binary normally launches the GUI and has no flag parser,
// so this lightweight scan lets an agent spawn it as a stdio MCP server
// without starting a second window.
func ParseStdioArgs(args []string) (endpoint string, ok bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--mcp-stdio" || arg == "-mcp-stdio" || arg == "--mcp-stdio=true" || arg == "-mcp-stdio=true":
			ok = true
		case strings.HasPrefix(arg, "--mcp-url="):
			endpoint = strings.TrimPrefix(arg, "--mcp-url=")
		case strings.HasPrefix(arg, "-mcp-url="):
			endpoint = strings.TrimPrefix(arg, "-mcp-url=")
		case (arg == "--mcp-url" || arg == "-mcp-url") && i+1 < len(args):
			endpoint = args[i+1]
			i++
		}
	}
	return endpoint, ok
}

// RunStdioBridge serves the MCP tool set over stdin/stdout by proxying to a
// running Grabby HTTP MCP endpoint (Streamable HTTP /mcp). It lets MCP clients
// that only support stdio launch a small process (the installed app binary
// with --mcp-stdio, or grabby-server --mcp-stdio) while the app keeps owning
// the database, scheduler and browser WebSocket connection.
func RunStdioBridge(ctx context.Context, endpoint, token string, logger *log.Logger) error {
	if logger == nil {
		logger = log.New(os.Stderr, "grabby-mcp: ", log.LstdFlags)
	}

	cl, tools, err := connectStdioBridge(ctx, endpoint, token)
	if err != nil {
		return err
	}
	defer func() { _ = cl.Close() }()

	mcpSvr := server.NewMCPServer("Grabby", stdioBridgeVersion,
		server.WithToolCapabilities(true),
		server.WithRecovery(),
	)
	for _, remoteTool := range tools {
		tool := remoteTool
		name := tool.Name
		mcpSvr.AddTool(tool, func(callCtx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			req.Params.Name = name
			res, err := cl.CallTool(callCtx, req)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("%s failed: %s", name, err.Error())), nil
			}
			return res, nil
		})
	}

	stdio := server.NewStdioServer(mcpSvr)
	stdio.SetErrorLogger(logger)
	return stdio.Listen(ctx, os.Stdin, os.Stdout)
}

// connectStdioBridge finds the running Grabby MCP endpoint and initializes a
// client plus the remote tool list. With no explicit endpoint it tries the
// default port first and then scans the small range the desktop app uses when
// its preferred port is busy.
func connectStdioBridge(ctx context.Context, endpoint, token string) (*client.Client, []mcp.Tool, error) {
	if endpoint == "" {
		endpoint = os.Getenv("GRABBY_MCP_URL")
	}
	if endpoint == "" {
		if base := strings.TrimSpace(os.Getenv("GRABBY_SERVER_URL")); base != "" {
			endpoint = mcpURLFromBase(base)
		}
	}

	var candidates []string
	if endpoint != "" {
		candidates = []string{endpoint}
	} else {
		for port := 5040; port < 5040+32; port++ {
			candidates = append(candidates, fmt.Sprintf("http://127.0.0.1:%d/mcp", port))
		}
	}

	var lastErr error
	for _, candidate := range candidates {
		tryCtx := ctx
		cancel := func() {}
		if endpoint == "" {
			tryCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
		}
		cl, tools, err := dialMCP(tryCtx, candidate, token)
		cancel()
		if err == nil {
			return cl, tools, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no Grabby server found")
	}
	return nil, nil, fmt.Errorf(
		"无法连接 Grabby MCP（%s）：%v。请确认 Grabby APP 或服务已启动，并在设置中开启 MCP 服务",
		endpointOrScan(endpoint), lastErr)
}

func endpointOrScan(endpoint string) string {
	if endpoint != "" {
		return endpoint
	}
	return "默认端口 5040-5071"
}

func mcpURLFromBase(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(base, "/mcp") {
		return base
	}
	return base + "/mcp"
}

func dialMCP(ctx context.Context, endpoint, token string) (*client.Client, []mcp.Tool, error) {
	opts := []transport.StreamableHTTPCOption{
		transport.WithHTTPBasicClient(&http.Client{Timeout: 30 * time.Minute}),
	}
	if token != "" {
		opts = append(opts, transport.WithHTTPHeaders(map[string]string{
			"X-Grabby-Token": token,
		}))
	}
	cl, err := client.NewStreamableHttpClient(endpoint, opts...)
	if err != nil {
		return nil, nil, err
	}
	if err := cl.Start(ctx); err != nil {
		_ = cl.Close()
		return nil, nil, err
	}
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{
		Name:    "grabby-stdio-bridge",
		Version: stdioBridgeVersion,
	}
	if _, err := cl.Initialize(ctx, initReq); err != nil {
		_ = cl.Close()
		return nil, nil, err
	}
	res, err := cl.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		_ = cl.Close()
		return nil, nil, err
	}
	return cl, res.Tools, nil
}
