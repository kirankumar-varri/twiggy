// Package security_test verifies frozen security invariants directly against MCP contracts and GraphQL schema.
package security_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type mcpContract struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Annotations struct {
		ReadOnlyHint    bool `json:"readOnlyHint"`
		DestructiveHint bool `json:"destructiveHint"`
		IdempotentHint  bool `json:"idempotentHint"`
	} `json:"annotations"`
	InputSchema  map[string]any `json:"inputSchema"`
	OutputSchema map[string]any `json:"outputSchema"`
	ErrorSchema  map[string]any `json:"errorSchema"`
}

var canonicalTools = []string{
	"add_to_cart",
	"cancel_order",
	"get_menu",
	"place_order",
	"preview_order",
	"search_restaurants",
	"track_order",
	"view_cart",
}

func loadContracts(t *testing.T) map[string]mcpContract {
	t.Helper()
	dir := filepath.Join("..", "..", "contracts", "mcp")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read contracts dir: %v", err)
	}
	out := make(map[string]mcpContract)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read contract %s: %v", e.Name(), err)
		}
		var c mcpContract
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("parse contract %s: %v", e.Name(), err)
		}
		out[c.Name] = c
	}
	return out
}

func loadGraphQLSchema(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "graph", "schema", "schema.graphqls")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read graphql schema: %v", err)
	}
	return string(raw)
}

func TestSEC_10_NoForbiddenToolsInContracts(t *testing.T) {
	contracts := loadContracts(t)
	if len(contracts) != 8 {
		t.Fatalf("expected exactly 8 MCP contracts, got %d", len(contracts))
	}
	names := make([]string, 0, len(contracts))
	forbiddenSubstrings := []string{"approve", "shell", "exec", "sql", "http", "fetch", "admin", "bash", "cmd"}
	for name := range contracts {
		names = append(names, name)
		lower := strings.ToLower(name)
		for _, bad := range forbiddenSubstrings {
			if strings.Contains(lower, bad) {
				t.Fatalf("forbidden tool keyword %q found in MCP tool %q", bad, name)
			}
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, canonicalTools) {
		t.Fatalf("contract tools %v do not match canonical set %v", names, canonicalTools)
	}
}

func TestSEC_14_PlaceOrderContractRequiresConfirmation(t *testing.T) {
	contracts := loadContracts(t)
	po, ok := contracts["place_order"]
	if !ok {
		t.Fatal("missing place_order contract")
	}
	if !po.Annotations.DestructiveHint {
		t.Fatal("place_order must set annotations.destructiveHint = true")
	}
	descLower := strings.ToLower(po.Description)
	if !strings.Contains(descLower, "never") || !strings.Contains(descLower, "approv") {
		t.Fatalf("place_order description must warn never to call before explicit approval, got: %q", po.Description)
	}
	rawReq, ok := po.InputSchema["required"].([]any)
	if !ok {
		t.Fatal("place_order inputSchema.required must be an array")
	}
	var hasConfID bool
	for _, r := range rawReq {
		if s, ok := r.(string); ok && s == "confirmation_id" {
			hasConfID = true
		}
	}
	if !hasConfID {
		t.Fatalf("place_order inputSchema.required must include confirmation_id, got %v", rawReq)
	}
}

func TestSEC_06_ContractsIsolateUntrustedText(t *testing.T) {
	contracts := loadContracts(t)

	sr := contracts["search_restaurants"]
	srProps, _ := sr.OutputSchema["properties"].(map[string]any)
	restaurants, _ := srProps["restaurants"].(map[string]any)
	items, _ := restaurants["items"].(map[string]any)
	itemProps, _ := items["properties"].(map[string]any)
	if _, ok := itemProps["untrusted_text"]; !ok {
		t.Fatal("search_restaurants output must isolate restaurant text under untrusted_text")
	}
	if _, hasDesc := itemProps["description"]; hasDesc {
		t.Fatal("search_restaurants output must not expose raw description field")
	}

	gm := contracts["get_menu"]
	gmProps, _ := gm.OutputSchema["properties"].(map[string]any)
	if _, ok := gmProps["untrusted_text"]; !ok {
		t.Fatal("get_menu output must isolate restaurant text under untrusted_text")
	}
	if _, hasDesc := gmProps["description"]; hasDesc {
		t.Fatal("get_menu output must not expose raw description field")
	}
}

func TestSEC_15_ContractsCapSearchLimit(t *testing.T) {
	contracts := loadContracts(t)
	sr := contracts["search_restaurants"]
	props, _ := sr.InputSchema["properties"].(map[string]any)
	limit, ok := props["limit"].(map[string]any)
	if !ok {
		t.Fatal("search_restaurants inputSchema missing limit property")
	}
	maxVal, ok := limit["maximum"].(float64)
	if !ok || maxVal > 10 || maxVal < 1 {
		t.Fatalf("search_restaurants limit.maximum must be <= 10, got %v", limit["maximum"])
	}
	outProps, _ := sr.OutputSchema["properties"].(map[string]any)
	restaurants, _ := outProps["restaurants"].(map[string]any)
	maxItems, ok := restaurants["maxItems"].(float64)
	if !ok || maxItems > 10 || maxItems < 1 {
		t.Fatalf("search_restaurants output restaurants.maxItems must be <= 10, got %v", restaurants["maxItems"])
	}
}

func TestSEC_01_ContractsUseIntegerPaise(t *testing.T) {
	contracts := loadContracts(t)
	moneyRe := regexp.MustCompile(`(?i)(price|subtotal|fee|tax|discount|total|paise|amount)`)

	var walk func(tool, path string, node any)
	walk = func(tool, path string, node any) {
		m, ok := node.(map[string]any)
		if !ok {
			return
		}
		if props, ok := m["properties"].(map[string]any); ok {
			for k, v := range props {
				if k == "price_band" || k == "total_returned" {
					continue
				}
				if moneyRe.MatchString(k) {
					if !strings.HasSuffix(k, "_paise") {
						t.Errorf("contract %s field %s.%s is a money field not suffixed with _paise", tool, path, k)
					}
					pm, _ := v.(map[string]any)
					if !isIntegerSchemaType(pm["type"]) {
						t.Errorf("contract %s money field %s.%s must be integer, got type=%v", tool, path, k, pm["type"])
					}
				}
				walk(tool, path+"."+k, v)
			}
		}
		if items, ok := m["items"]; ok {
			walk(tool, path+"[]", items)
		}
	}

	for name, c := range contracts {
		walk(name, "input", c.InputSchema)
		walk(name, "output", c.OutputSchema)
	}
}

func isIntegerSchemaType(raw any) bool {
	switch tv := raw.(type) {
	case string:
		return tv == "integer"
	case []any:
		for _, elem := range tv {
			if s, ok := elem.(string); ok && s != "integer" && s != "null" {
				return false
			}
		}
		return len(tv) > 0
	default:
		return false
	}
}

func TestSEC_14_GraphQLCannotSetApprovedOrPrice(t *testing.T) {
	schema := loadGraphQLSchema(t)

	// Extract Mutation block.
	mutBlock := extractGraphQLBlock(t, schema, "type Mutation {")
	lines := strings.Split(mutBlock, "\n")
	publicMutations := map[string]bool{
		"signUp":         true,
		"signIn":         true,
		"refreshSession": true,
	}

	fieldNameRe := regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*(?:\([^)]*\))?\s*:`)
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		lower := strings.ToLower(trim)
		if strings.Contains(lower, "pricepaise") {
			t.Fatalf("mutation must never accept client pricePaise: %s", trim)
		}
		if strings.Contains(lower, "approved") {
			t.Fatalf("mutation must never accept client APPROVED state: %s", trim)
		}
		m := fieldNameRe.FindStringSubmatch(trim)
		if len(m) == 2 && !publicMutations[m[1]] {
			if !strings.Contains(trim, "@auth") {
				t.Errorf("private mutation %q is missing @auth directive: %s", m[1], trim)
			}
		}
	}

	// Verify all Query fields require @auth.
	queryBlock := extractGraphQLBlock(t, schema, "type Query {")
	for _, line := range strings.Split(queryBlock, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		m := fieldNameRe.FindStringSubmatch(trim)
		if len(m) == 2 && !strings.Contains(trim, "@auth") {
			t.Errorf("private query %q is missing @auth directive: %s", m[1], trim)
		}
	}
}

func TestSEC_04_GraphQLUsesPolicyViolationUnions(t *testing.T) {
	schema := loadGraphQLSchema(t)
	requiredUnions := []string{
		"AddToCartResult",
		"UpdateCartItemResult",
		"PreviewOrderResult",
		"PlaceOrderResult",
	}
	for _, name := range requiredUnions {
		re := regexp.MustCompile(`union\s+` + regexp.QuoteMeta(name) + `\s*=\s*([^\n]+)`)
		m := re.FindStringSubmatch(schema)
		if len(m) < 2 {
			t.Fatalf("missing union %s in schema.graphqls", name)
		}
		if !strings.Contains(m[1], "PolicyViolation") {
			t.Fatalf("union %s must include PolicyViolation, got: %s", name, m[1])
		}
	}
}

func TestSEC_15_ContractsDisallowUnknownInputFields(t *testing.T) {
	contracts := loadContracts(t)
	if len(contracts) != 8 {
		t.Fatalf("expected exactly 8 MCP contracts, got %d", len(contracts))
	}
	for _, name := range canonicalTools {
		c, ok := contracts[name]
		if !ok {
			t.Fatalf("missing contract %q", name)
		}
		ap, exists := c.InputSchema["additionalProperties"]
		if !exists {
			t.Errorf("contract %s inputSchema missing additionalProperties: false", name)
			continue
		}
		b, ok := ap.(bool)
		if !ok || b {
			t.Errorf("contract %s inputSchema must set additionalProperties to false, got %#v", name, ap)
		}
	}

	// Assert AUD-004 bounds and enums.
	gm := contracts["get_menu"]
	gmProps, _ := gm.OutputSchema["properties"].(map[string]any)
	untrusted, _ := gmProps["untrusted_text"].(map[string]any)
	if maxLen, ok := untrusted["maxLength"].(float64); !ok || maxLen <= 0 || maxLen > 500 {
		t.Errorf("get_menu untrusted_text.maxLength must be in 1..500, got %v", untrusted["maxLength"])
	}
	gmDishes, _ := gmProps["dishes"].(map[string]any)
	gmDishItems, _ := gmDishes["items"].(map[string]any)
	gmDishProps, _ := gmDishItems["properties"].(map[string]any)
	spice, _ := gmDishProps["spice_level"].(map[string]any)
	if minV, ok := spice["minimum"].(float64); !ok || minV != 0 {
		t.Errorf("get_menu dishes[].spice_level.minimum must be 0, got %v", spice["minimum"])
	}
	if maxV, ok := spice["maximum"].(float64); !ok || maxV != 5 {
		t.Errorf("get_menu dishes[].spice_level.maximum must be 5, got %v", spice["maximum"])
	}
	price, _ := gmDishProps["price_paise"].(map[string]any)
	if minV, ok := price["minimum"].(float64); !ok || minV != 0 {
		t.Errorf("get_menu dishes[].price_paise.minimum must be 0, got %v", price["minimum"])
	}

	for _, cartTool := range []string{"add_to_cart", "view_cart"} {
		ct := contracts[cartTool]
		outProps, _ := ct.OutputSchema["properties"].(map[string]any)
		items, _ := outProps["items"].(map[string]any)
		if maxItems, ok := items["maxItems"].(float64); !ok || maxItems != 25 {
			t.Errorf("%s output items.maxItems must be 25, got %v", cartTool, items["maxItems"])
		}
	}

	wantStatuses := []string{"PLACED", "ACCEPTED", "PREPARING", "OUT_FOR_DELIVERY", "DELIVERED", "CANCELLED"}
	for _, orderTool := range []string{"track_order", "cancel_order"} {
		ot := contracts[orderTool]
		outProps, _ := ot.OutputSchema["properties"].(map[string]any)
		events, _ := outProps["events"].(map[string]any)
		evItems, _ := events["items"].(map[string]any)
		evProps, _ := evItems["properties"].(map[string]any)
		statusProp, _ := evProps["status"].(map[string]any)
		rawEnum, _ := statusProp["enum"].([]any)
		gotStatuses := make([]string, 0, len(rawEnum))
		for _, v := range rawEnum {
			if s, ok := v.(string); ok {
				gotStatuses = append(gotStatuses, s)
			}
		}
		if !slices.Equal(gotStatuses, wantStatuses) {
			t.Errorf("%s events[].status enum = %v, want %v", orderTool, gotStatuses, wantStatuses)
		}
	}

	co := contracts["cancel_order"]
	if co.Annotations.IdempotentHint {
		t.Errorf("cancel_order annotations.idempotentHint must be false")
	}
}

func TestSEC_16_EnvExampleHygiene(t *testing.T) {
	path := filepath.Join("..", "..", ".env.example")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read .env.example: %v", err)
	}
	env := make(map[string]string)
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		k, v, ok := strings.Cut(trim, "=")
		if !ok {
			continue
		}
		env[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if _, hasCORS := env["CORS_ALLOWED_ORIGINS"]; hasCORS {
		if _, hasAllowed := env["ALLOWED_ORIGINS"]; hasAllowed {
			t.Fatal(".env.example must not duplicate CORS_ALLOWED_ORIGINS and ALLOWED_ORIGINS")
		}
	}
	if strings.TrimSpace(env["ALLOWED_ORIGINS"]) == "" {
		t.Fatal(".env.example must define a non-empty ALLOWED_ORIGINS")
	}
	if strings.TrimSpace(env["ALLOWED_ORIGINS"]) == "*" {
		t.Fatal(".env.example ALLOWED_ORIGINS must never be wildcard '*'")
	}
	if strings.TrimSpace(env["GEMINI_MODEL"]) == "" {
		t.Fatal(".env.example must set a non-empty pinned GEMINI_MODEL")
	}
}

func extractGraphQLBlock(t *testing.T, schema, header string) string {
	t.Helper()
	idx := strings.Index(schema, header)
	if idx < 0 {
		t.Fatalf("could not find %q in schema.graphqls", header)
	}
	rest := schema[idx+len(header):]
	end := strings.Index(rest, "}")
	if end < 0 {
		t.Fatalf("unterminated block for %q in schema.graphqls", header)
	}
	return rest[:end]
}
