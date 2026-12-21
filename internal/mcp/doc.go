// Package mcp implements the Twiggy Genie remote MCP server over Streamable HTTP
// (JSON-RPC 2.0) and an in-process client running through the identical handler,
// authentication, rate-limiting, validation, and output-hygiene pipeline.
//
// Transport note: This implementation uses the Go standard library net/http and
// encoding/json directly so the package has zero external module dependencies.
// Its CommerceService, Authenticator, and NewInMemoryClient boundaries are kept
// narrow so the transport layer can be swapped onto
// github.com/modelcontextprotocol/go-sdk/mcp when external dependencies are pinned.
package mcp
