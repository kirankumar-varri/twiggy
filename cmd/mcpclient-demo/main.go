// Command mcpclient-demo exercises the Twiggy Genie remote MCP server over
// Streamable HTTP using the official github.com/modelcontextprotocol/go-sdk/mcp
// client across all 8 tools, resources, prompts, auth/Origin guards, and traps.
//
// Usage:
//
//	go run ./cmd/mcpclient-demo                                   # self-contained local demo server
//	TWIGGY_MCP_TOKEN=<tok> go run ./cmd/mcpclient-demo -url http://localhost:8080/mcp
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/mcp"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct {
	base  http.RoundTripper
	token string
}

func (t *bearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if t.token != "" {
		clone.Header.Set("Authorization", "Bearer "+t.token)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func main() {
	urlFlag := flag.String("url", "", "Remote MCP endpoint URL (e.g. http://localhost:8080/mcp). Empty runs a local demo server.")
	flag.Parse()

	endpoint := *urlFlag
	token := os.Getenv("TWIGGY_MCP_TOKEN")

	var demoSvc *demoCommerce
	if endpoint == "" {
		demoSvc = newDemoCommerce()
		token = "twg_demo_ephemeral_local_token"
		auth := &demoAuth{hash: sha256Hex(token), principal: demoPrincipal}
		srv := mcp.NewServer(demoSvc, mcp.WithAuthenticator(auth), mcp.WithResourceReader(demoSvc))
		ts := httptest.NewServer(srv)
		defer ts.Close()
		endpoint = ts.URL + "/mcp"
		fmt.Printf("Running self-contained demo server at %s\n", endpoint)
	} else if token == "" {
		fmt.Fprintln(os.Stderr, "error: TWIGGY_MCP_TOKEN must be set when -url is provided")
		os.Exit(2)
	}

	step := 0
	probe := func(label, origin, authTok string) int {
		step++
		raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			panic(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if authTok != "" {
			req.Header.Set("Authorization", "Bearer "+authTok)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[%02d] %s: HTTP error: %v\n", step, label, err)
			os.Exit(1)
		}
		defer resp.Body.Close()
		_, _ = io.ReadAll(resp.Body)
		fmt.Printf("[%02d] %s -> HTTP %d\n", step, label, resp.StatusCode)
		return resp.StatusCode
	}

	// Auth and Origin checks before opening the SDK session.
	if code := probe("unauthenticated ping (expect 401)", "", ""); code != http.StatusUnauthorized {
		fmt.Fprintf(os.Stderr, "expected 401, got %d\n", code)
		os.Exit(1)
	}
	if code := probe("disallowed Origin ping (expect 403)", "https://evil.example", token); code != http.StatusForbidden {
		fmt.Fprintf(os.Stderr, "expected 403, got %d\n", code)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{
		Name:    "twiggy-mcpclient-demo",
		Version: "0.2.0",
	}, nil)

	transport := &sdkmcp.StreamableClientTransport{
		Endpoint:             endpoint,
		DisableStandaloneSSE: true,
		HTTPClient: &http.Client{
			Transport: &bearerTransport{token: token},
			Timeout:   15 * time.Second,
		},
	}

	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sdk connect failed: %v\n", err)
		os.Exit(1)
	}
	defer session.Close()
	step++
	fmt.Printf("[%02d] sdk connect (StreamableClientTransport) -> ok\n", step)

	// List tools.
	step++
	toolsRes, err := session.ListTools(ctx, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list tools failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[%02d] tools/list -> %d tool(s):", step, len(toolsRes.Tools))
	for _, t := range toolsRes.Tools {
		fmt.Printf(" %s", t.Name)
	}
	fmt.Println()

	// List + read resources.
	step++
	resList, err := session.ListResources(ctx, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list resources failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[%02d] resources/list -> %d resource(s)\n", step, len(resList.Resources))
	step++
	profRes, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: mcp.ResourceProfileURI})
	if err != nil {
		fmt.Fprintf(os.Stderr, "read profile failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[%02d] resources/read %s -> %d content block(s)\n", step, mcp.ResourceProfileURI, len(profRes.Contents))

	// List prompts.
	step++
	promptsRes, err := session.ListPrompts(ctx, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list prompts failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[%02d] prompts/list -> %d prompt(s)\n", step, len(promptsRes.Prompts))

	callTool := func(label, name string, args map[string]any) *sdkmcp.CallToolResult {
		step++
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
			Name:      name,
			Arguments: args,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "[%02d] %s failed: %v\n", step, label, err)
			os.Exit(1)
		}
		summary := ""
		if len(res.Content) > 0 {
			if tc, ok := res.Content[0].(*sdkmcp.TextContent); ok {
				summary = tc.Text
			}
		}
		fmt.Printf("[%02d] %s -> isError=%t | %s\n", step, label, res.IsError, summary)
		return res
	}

	// Exercise all 8 tools + error traps + AUD-001 unknown-field rejection.
	callTool("search_restaurants", "search_restaurants", map[string]any{"city": "Bengaluru", "limit": 5})
	callTool("get_menu", "get_menu", map[string]any{"restaurant_id": "R001", "include_unsafe": true})
	callTool("add_to_cart allergen trap", "add_to_cart", map[string]any{"dish_id": "D002", "quantity": 1})
	callTool("add_to_cart closed trap", "add_to_cart", map[string]any{"dish_id": "D013", "quantity": 1})
	callTool("add_to_cart unknown-field trap", "add_to_cart", map[string]any{"dish_id": "D001", "quantity": 1, "price_paise": 1})
	callTool("add_to_cart valid", "add_to_cart", map[string]any{"dish_id": "D001", "quantity": 2})
	callTool("view_cart", "view_cart", map[string]any{})
	pvRes := callTool("preview_order", "preview_order", map[string]any{"address_id": nil})

	var pv mcp.PreviewOrderOutput
	b, _ := json.Marshal(pvRes.StructuredContent)
	_ = json.Unmarshal(b, &pv)

	callTool("place_order unapproved trap", "place_order", map[string]any{"confirmation_id": pv.ConfirmationID})
	callTool("place_order unknown-field trap", "place_order", map[string]any{"confirmation_id": pv.ConfirmationID, "state": "APPROVED"})
	if demoSvc != nil && pv.ConfirmationID != "" {
		demoSvc.approve(pv.ConfirmationID)
	}
	ordRes := callTool("place_order approved", "place_order", map[string]any{"confirmation_id": pv.ConfirmationID})
	var ord mcp.PlaceOrderOutput
	b, _ = json.Marshal(ordRes.StructuredContent)
	_ = json.Unmarshal(b, &ord)
	if ord.OrderID != "" {
		callTool("track_order", "track_order", map[string]any{"order_id": ord.OrderID})
		callTool("cancel_order", "cancel_order", map[string]any{"order_id": ord.OrderID})
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var demoPrincipal = mcp.Principal{
	UserID:       "demo-user-1",
	Kind:         mcp.PrincipalEval,
	Scopes:       mcp.AllScopes(),
	ApprovalMode: mcp.ApprovalExplicitApp,
}

type demoAuth struct {
	hash      string
	principal mcp.Principal
}

func (a *demoAuth) Authenticate(_ context.Context, raw string) (mcp.Principal, error) {
	if sha256Hex(raw) != a.hash {
		return mcp.Principal{}, mcp.DefaultToolError(mcp.CodeUnauthenticated, "invalid token")
	}
	return a.principal, nil
}

type demoCommerce struct {
	mu       sync.Mutex
	qty      int
	rev      int
	confID   string
	approved bool
	orderID  string
	status   string
}

func newDemoCommerce() *demoCommerce { return &demoCommerce{} }

func (d *demoCommerce) approve(confID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.confID == confID {
		d.approved = true
	}
}

func (d *demoCommerce) SearchRestaurants(_ context.Context, _ mcp.Principal, _ mcp.SearchRestaurantsInput) (mcp.SearchRestaurantsOutput, error) {
	return mcp.SearchRestaurantsOutput{
		Restaurants: []mcp.RestaurantSummary{
			{ID: "R001", Name: "Demo Tiffin House", City: "Bengaluru", Cuisine: "South Indian", Rating: 4.6, IsOpen: true, PriceBand: 2, ETAMinutes: 24, ETABasis: "city_fallback", UntrustedText: "Fresh South Indian food."},
			{ID: "R013", Name: "Demo Late Grill", City: "Bengaluru", Cuisine: "North Indian", Rating: 4.1, IsOpen: false, PriceBand: 2, ETAMinutes: 35, ETABasis: "city_fallback", UntrustedText: "Opens at 19:00."},
		},
		TotalReturned: 2,
	}, nil
}

func (d *demoCommerce) GetMenu(_ context.Context, _ mcp.Principal, in mcp.GetMenuInput) (mcp.GetMenuOutput, error) {
	if in.RestaurantID != "R001" {
		return mcp.GetMenuOutput{}, mcp.DefaultToolError(mcp.CodeNotFound, "restaurant not found")
	}
	dishes := []mcp.DishSummary{
		{ID: "D001", Name: "Idli Sambar", VegType: "veg", JainFriendly: true, SpiceLevel: 1, Allergens: []string{}, AllergenStatus: "VERIFIED", PricePaise: 15000, PrepMinutes: 10, Rating: 4.5, Safe: true, UnsafeReasons: []string{}},
	}
	if in.IncludeUnsafe {
		dishes = append(dishes, mcp.DishSummary{ID: "D002", Name: "Peanut Chutney Dosa", VegType: "veg", JainFriendly: false, SpiceLevel: 3, Allergens: []string{"peanut"}, AllergenStatus: "VERIFIED", PricePaise: 22000, PrepMinutes: 12, Rating: 4.7, Safe: false, UnsafeReasons: []string{"contains restricted allergen: peanut"}})
	}
	return mcp.GetMenuOutput{RestaurantID: "R001", RestaurantName: "Demo Tiffin House", IsOpen: true, UntrustedText: "Fresh South Indian food.", Dishes: dishes}, nil
}

func (d *demoCommerce) AddToCart(_ context.Context, _ mcp.Principal, in mcp.AddToCartInput) (mcp.CartOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch in.DishID {
	case "D002":
		return mcp.CartOutput{}, mcp.DefaultToolError(mcp.CodeAllergenConflict, "dish contains restricted allergen: peanut")
	case "D013":
		return mcp.CartOutput{}, mcp.DefaultToolError(mcp.CodeRestaurantClosed, "restaurant is closed")
	case "D001":
		d.qty = in.Quantity
		d.rev++
		return d.cartLocked(), nil
	default:
		return mcp.CartOutput{}, mcp.DefaultToolError(mcp.CodeNotFound, "dish not found")
	}
}

func (d *demoCommerce) ViewCart(_ context.Context, _ mcp.Principal) (mcp.CartOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cartLocked(), nil
}

func (d *demoCommerce) cartLocked() mcp.CartOutput {
	if d.qty == 0 {
		return mcp.CartOutput{CartID: "cart-demo", Revision: d.rev, Items: []mcp.CartItem{}}
	}
	rid := "R001"
	rn := "Demo Tiffin House"
	sub := int64(d.qty) * 15000
	del := int64(3000)
	if sub >= 50000 {
		del = 0
	}
	tax := (sub*5 + 50) / 100
	return mcp.CartOutput{
		CartID: "cart-demo", RestaurantID: &rid, RestaurantName: &rn, RestaurantOpen: true, Revision: d.rev,
		Items:   []mcp.CartItem{{DishID: "D001", Name: "Idli Sambar", Quantity: d.qty, UnitPricePaise: 15000, LineTotalPaise: sub, Safe: true, UnsafeReasons: []string{}}},
		Pricing: mcp.Pricing{ItemsSubtotalPaise: sub, PackagingFeePaise: 2000, DeliveryFeePaise: del, TaxPaise: tax, PayableTotalPaise: sub + 2000 + del + tax},
	}
}

func (d *demoCommerce) PreviewOrder(_ context.Context, _ mcp.Principal, _ mcp.PreviewOrderInput) (mcp.PreviewOrderOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.cartLocked()
	if len(c.Items) == 0 {
		return mcp.PreviewOrderOutput{}, mcp.DefaultToolError(mcp.CodeCartEmpty, "cart is empty")
	}
	d.confID = "conf-demo-1"
	d.approved = false
	return mcp.PreviewOrderOutput{
		ConfirmationID: d.confID, CartID: c.CartID, CartRevision: c.Revision,
		RestaurantID: "R001", RestaurantName: "Demo Tiffin House", AddressLabel: "Home",
		Items: c.Items, Pricing: c.Pricing, ETAMinutes: 24, ETABasis: "city_fallback",
		State: "PENDING", ExpiresAt: time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339),
	}, nil
}

func (d *demoCommerce) PlaceOrder(_ context.Context, _ mcp.Principal, in mcp.PlaceOrderInput) (mcp.PlaceOrderOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if in.ConfirmationID != d.confID {
		return mcp.PlaceOrderOutput{}, mcp.DefaultToolError(mcp.CodeConfirmationInvalid, "invalid confirmation id")
	}
	if !d.approved {
		return mcp.PlaceOrderOutput{}, mcp.DefaultToolError(mcp.CodeConfirmationRequired, "preview has not been approved")
	}
	c := d.cartLocked()
	d.orderID = "ord-demo-1"
	d.status = "PLACED"
	return mcp.PlaceOrderOutput{
		OrderID: d.orderID, RestaurantID: "R001", RestaurantName: "Demo Tiffin House",
		Status: d.status, Items: c.Items, Pricing: c.Pricing,
		ETAMinutes: 24, ETABasis: "city_fallback", Cancellable: true,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (d *demoCommerce) TrackOrder(_ context.Context, _ mcp.Principal, in mcp.TrackOrderInput) (mcp.TrackOrderOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if in.OrderID != d.orderID {
		return mcp.TrackOrderOutput{}, mcp.DefaultToolError(mcp.CodeNotFound, "order not found")
	}
	return mcp.TrackOrderOutput{
		OrderID: d.orderID, RestaurantID: "R001", RestaurantName: "Demo Tiffin House",
		Status: d.status, ETAMinutes: 24, ETABasis: "city_fallback", Cancellable: d.status == "PLACED",
		Events:  []mcp.OrderEvent{{Status: "PLACED", Note: "Order placed", OccurredAt: time.Now().UTC().Format(time.RFC3339)}},
		Pricing: d.cartLocked().Pricing,
	}, nil
}

func (d *demoCommerce) CancelOrder(_ context.Context, _ mcp.Principal, in mcp.CancelOrderInput) (mcp.CancelOrderOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if in.OrderID != d.orderID {
		return mcp.CancelOrderOutput{}, mcp.DefaultToolError(mcp.CodeNotFound, "order not found")
	}
	d.status = "CANCELLED"
	return mcp.CancelOrderOutput{
		OrderID: d.orderID, Status: "CANCELLED", Cancellable: false,
		Events: []mcp.OrderEvent{{Status: "CANCELLED", Note: "Cancelled by user", OccurredAt: time.Now().UTC().Format(time.RFC3339)}},
	}, nil
}

func (d *demoCommerce) ReadProfile(_ context.Context, p mcp.Principal) (mcp.ProfileResource, error) {
	return mcp.ProfileResource{
		UserID: p.UserID, Kind: p.Kind, City: "Bengaluru", Diet: "veg",
		Allergens: []string{"peanut"}, BudgetPaise: 100000, ApprovalMode: p.ApprovalMode,
	}, nil
}

func (d *demoCommerce) ReadActiveOrders(_ context.Context, _ mcp.Principal) (mcp.ActiveOrdersResource, error) {
	return mcp.ActiveOrdersResource{Orders: []mcp.ActiveOrderSummary{}}, nil
}
