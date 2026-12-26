package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

const (
	methodCallTool = "tools/call"
	unknownTool    = "unknown"
)

// spanToolName bounds a client-chosen tool name to the registered set, so it
// can never become an unbounded (or attacker-written) span name.
func spanToolName(name string) string {
	switch name {
	case "get_delivery_offer", "get_promise", "list_promises_by_order",
		"list_promise_books", "get_current_policy", "estimate_delivery":
		return name
	}
	return unknownTool
}

// traceToolCalls runs every tools/call, those the SDK refuses included, in one
// span "mcp.tool <name>". A failure marks the span without any error text,
// which can quote the caller's arguments.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != methodCallTool {
			return next(ctx, method, req)
		}
		name := unknownTool
		if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && p != nil {
			name = spanToolName(p.Name)
		}
		ctx, span := otel.Tracer("delivery-promise/inbound/mcp").Start(ctx, "mcp.tool "+name)
		defer span.End()
		span.SetAttributes(attribute.String("mcp.tool.name", name))

		res, err := next(ctx, method, req)
		if r, ok := res.(*mcp.CallToolResult); err != nil || (ok && r != nil && r.IsError) {
			span.SetStatus(codes.Error, "tool call failed")
		}
		return res, err
	}
}
