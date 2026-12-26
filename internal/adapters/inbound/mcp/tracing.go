package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the OTel instrumentation scope for MCP tool spans.
const tracerName = "github.com/claudioed/node-topology/internal/adapters/inbound/mcp"

// spanTools bounds the client-chosen tool name used in a span name.
var spanTools = map[string]bool{
	"get_node": true, "list_nodes": true, "list_lanes": true,
	"resolve_service_area": true, "get_region": true, "list_regions": true,
	"get_disruption": true, "list_disruptions": true,
}

// traceCalls opens one span per tools/call and resources/read, including the
// calls the SDK refuses before a handler runs. Error text is never recorded:
// it can quote the arguments.
func traceCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		name, attr := spanFor(method, req)
		if name == "" {
			return next(ctx, method, req)
		}
		ctx, span := otel.Tracer(tracerName).Start(ctx, name, trace.WithAttributes(attr))
		defer span.End()
		res, err := next(ctx, method, req)
		if failed(res, err) {
			span.SetStatus(codes.Error, "call failed")
		}
		return res, err
	}
}

// spanFor names the span of a traced method; the name is empty for any other.
func spanFor(method string, req mcp.Request) (string, attribute.KeyValue) {
	switch method {
	case "resources/read":
		return "mcp.resource service_area", attribute.String("mcp.method.name", method)
	case "tools/call":
		tool := "unknown"
		if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && spanTools[p.Name] {
			tool = p.Name
		}
		return "mcp.tool " + tool, attribute.String("mcp.tool.name", tool)
	}
	return "", attribute.KeyValue{}
}

// failed reports a protocol error or an isError tool result.
func failed(res mcp.Result, err error) bool {
	if err != nil {
		return true
	}
	tool, ok := res.(*mcp.CallToolResult)
	return ok && tool != nil && tool.IsError
}
