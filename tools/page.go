package tools

import (
	"github.com/basebandit/kai"
	"github.com/mark3labs/mcp-go/mcp"
)

// pagingParams declares the parameters read by pageFromRequest.
func pagingParams() mcp.ToolOption {
	return func(tool *mcp.Tool) {
		mcp.WithNumber("limit", mcp.Description("Maximum number of results to return (default 100)"))(tool)
		mcp.WithString("continue", mcp.Description("Token from a previous result, to get the next page. Keep the other arguments the same."))(tool)
	}
}

func pageFromRequest(request mcp.CallToolRequest) kai.Page {
	var page kai.Page
	if limit, ok := request.GetArguments()["limit"].(float64); ok && limit > 0 {
		page.Limit = int64(limit)
	}
	if token, ok := request.GetArguments()["continue"].(string); ok {
		page.Continue = token
	}
	return page
}
