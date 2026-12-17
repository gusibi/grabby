package mcpiface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestParseStdioArgs(t *testing.T) {
	if _, ok := ParseStdioArgs([]string{"file.txt"}); ok {
		t.Fatal("plain launch args must not enable stdio bridge")
	}
	ep, ok := ParseStdioArgs([]string{"--mcp-stdio", "--mcp-url=http://127.0.0.1:5999/mcp"})
	if !ok || ep != "http://127.0.0.1:5999/mcp" {
		t.Fatalf("got endpoint=%q ok=%v", ep, ok)
	}
	ep, ok = ParseStdioArgs([]string{"--mcp-stdio", "--mcp-url", "http://localhost:1/mcp"})
	if !ok || ep != "http://localhost:1/mcp" {
		t.Fatalf("got endpoint=%q ok=%v", ep, ok)
	}
}

func TestMCPURLFromBase(t *testing.T) {
	cases := map[string]string{
		"http://localhost:5040":      "http://localhost:5040/mcp",
		"http://localhost:5040/":     "http://localhost:5040/mcp",
		"http://localhost:5040/mcp":  "http://localhost:5040/mcp",
		"http://localhost:5040/mcp/": "http://localhost:5040/mcp",
	}
	for in, want := range cases {
		if got := mcpURLFromBase(in); got != want {
			t.Errorf("mcpURLFromBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDialMCPInitializesAndListsTools(t *testing.T) {
	mcpSvr := server.NewMCPServer("Grabby", "test", server.WithToolCapabilities(true))
	mcpSvr.AddTool(mcp.NewTool("echo", mcp.WithString("text", mcp.Required())), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()
		return mcp.NewToolResultText("echo:" + args["text"].(string)), nil
	})
	streamable := server.NewStreamableHTTPServer(mcpSvr)
	mux := http.NewServeMux()
	mux.Handle("/mcp", streamable)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	cl, tools, err := dialMCP(context.Background(), ts.URL+"/mcp", "")
	if err != nil {
		t.Fatalf("dialMCP: %v", err)
	}
	defer cl.Close()
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools = %+v", tools)
	}
}
