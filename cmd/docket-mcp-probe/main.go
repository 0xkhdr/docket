// docket-mcp-probe is a compatibility fixture, not the product MCP server.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type probeInput struct{}

type probeOutput struct {
	Status string `json:"status"`
}

func main() {
	server := mcp.NewServer(&mcp.Implementation{Name: "docket-mcp-probe", Version: "0.1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "docket_probe",
		Description: "Return a fixed synthetic status without reading any workspace data.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ probeInput) (*mcp.CallToolResult, probeOutput, error) {
		return nil, probeOutput{Status: "docket-stdio-ok"}, nil
	})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
