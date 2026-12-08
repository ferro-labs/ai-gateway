// Package mcp implements the Model Context Protocol (MCP) 2025-11-25
// Streamable HTTP transport for the Ferro Labs AI Gateway.
//
// It defines the public configuration types (ServerConfig, ToolCallAuditFn) that
// callers embed in the gateway config, and provides a thread-safe client, a
// concurrent-safe server registry, and an agentic tool-call loop executor that
// integrates with gateway.Route.
package mcp

import (
	"encoding/json"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

// MCP protocol method names used in JSON-RPC calls.
const (
	mcpMethodInitialize = "initialize"
	mcpMethodToolsList  = "tools/list"
	mcpMethodToolsCall  = "tools/call"
)

// protocolVersion is the MCP revision the gateway requests, on both transports.
//
// It is the gateway's decision, not the library's "latest". mcp-go v1 moved
// LATEST_PROTOCOL_VERSION to the 2026-07-28 stateless core, which has no session
// and on which Client.Ping succeeds without any I/O. The registry confirms a
// suspected dead server with a ping before withdrawing its tools
// (watchTransport), so on that core a crashed stdio server would stay advertised
// and every call to it would fail.
//
// LATEST_LEGACY_PROTOCOL_VERSION is the newest revision negotiated through
// initialize — the stateful core the client, registry and executor are built
// on. Moving to the stateless core is a feature with its own death-detection
// design (#360, #361), not something a dependency bump should do on its own.
const protocolVersion = mcpgo.LATEST_LEGACY_PROTOCOL_VERSION

// ─── JSON-RPC 2.0 ────────────────────────────────────────────────────────────

// JSONRPCRequest is a JSON-RPC 2.0 request envelope.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// JSONRPCResponse is a JSON-RPC 2.0 response envelope.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// JSONRPCError is the error object nested inside a failed JSON-RPC 2.0 response.
type JSONRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// ─── MCP Protocol Types ───────────────────────────────────────────────────────

// Tool represents an MCP tool definition as returned by tools/list.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// ToolCallResult holds the result of a single tools/call invocation.
type ToolCallResult struct {
	Content []ContentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

// ContentBlock is a single piece of content returned by a tool call.
// Type is one of "text", "image", or "resource" (MCP 2025-11-25 §4.5).
//
// Phase 1 only extracts the text payload for conversation messages;
// non-text fields are decoded and preserved but not converted to prose.
type ContentBlock struct {
	Type string `json:"type"`
	// Text carries the content for type="text" blocks.
	Text string `json:"text,omitempty"`
	// Data and MimeType are populated for type="image" blocks.
	// Data is a base64-encoded payload; MimeType is e.g. "image/png".
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	// Resource holds the embedded resource object for type="resource" blocks.
	// Stored as raw JSON for forward compatibility with future MCP spec revisions.
	Resource json.RawMessage `json:"resource,omitempty"`
}

// ServerInfo describes the MCP server returned during the initialize handshake.
type ServerInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// ProtocolVersion is the MCP revision the server negotiated. It is a
	// top-level field of the initialize result, not part of the server's own
	// identity, and it is what the client checks against the revisions this
	// build understands.
	ProtocolVersion string       `json:"protocolVersion,omitempty"`
	Capabilities    Capabilities `json:"capabilities"`
}

// Capabilities advertised by an MCP server during initialization.
type Capabilities struct {
	Tools     *ToolsCapability     `json:"tools,omitempty"`
	Resources *ResourcesCapability `json:"resources,omitempty"`
	Prompts   *PromptsCapability   `json:"prompts,omitempty"`
}

// ToolsCapability advertises tool-related server capabilities.
type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// ResourcesCapability advertises resource-related server capabilities.
type ResourcesCapability struct {
	Subscribe   bool `json:"subscribe,omitempty"`
	ListChanged bool `json:"listChanged,omitempty"`
}

// PromptsCapability advertises prompt-related server capabilities.
type PromptsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}
