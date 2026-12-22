// Package mcp implements the Twiggy Genie remote MCP server over Streamable HTTP
// using the official github.com/modelcontextprotocol/go-sdk/mcp SDK (v1.9.1), plus
// an in-process client backed by mcp.NewInMemoryTransports() that enforces the
// identical authentication, rate-limiting, validation, scope, and output-hygiene
// pipeline as remote /mcp requests.
package mcp
