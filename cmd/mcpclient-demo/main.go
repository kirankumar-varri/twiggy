// Command mcpclient-demo exercises the Twiggy Genie remote MCP server over
// Streamable HTTP across all 8 tools plus representative policy and auth errors.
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
)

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
	do := func(label, origin, authTok string, body map[string]any) (int, []byte) {
		step++
		raw, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			panic(err)
		}
		req.Header.Set("Content-Type", "application/json")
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
		out, _ := io.ReadAll(resp.Body)
		fmt.Printf("[%02d] %s -> HTTP %d\n", step, label, resp.StatusCode)
		return resp.StatusCode, out
	}

	// Auth and Origin checks.
	do("unauthenticated ping (expect 401)", "", "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"})
	do("disallowed Origin ping (expect 403)", "https://evil.example", token, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"})

	// Initialize + tools/list.
	do("initialize", "", token, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": mcp.DefaultProtocolVersion},
	})
	_, listRaw := do("tools/list", "", token, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/list"})
	var listEnv struct {
		Result struct {
			Tools []mcp.ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal(listRaw, &listEnv)
	fmt.Printf("     Registered tools (%d):", len(listEnv.Result.Tools))
	for _, td := range listEnv.Result.Tools {
		fmt.Printf(" %s", td.Name)
	}
	fmt.Println()

	callTool := func(id int, name string, args any) mcp.CallToolResult {
		_, raw := do("tools/call "+name, "", token, map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params":  map[string]any{"name": name, "arguments": args},
		})
		var env struct {
			Result mcp.CallToolResult `json:"result"`
		}
		_ = json.Unmarshal(raw, &env)
		if len(env.Result.Content) > 0 {
			fmt.Printf("     isError=%t | %s\n", env.Result.IsError, env.Result.Content[0].Text)
		}
		return env.Result
	}

	// Exercise all 8 tools + error cases.
	callTool(5, "search_restaurants", map[string]any{"city": "Bengaluru", "limit": 5})
	callTool(6, "get_menu", map[string]any{"restaurant_id": "R001", "include_unsafe": true})
	callTool(7, "add_to_cart", map[string]any{"dish_id": "D002", "quantity": 1}) // allergen conflict
	callTool(8, "add_to_cart", map[string]any{"dish_id": "D013", "quantity": 1}) // closed restaurant
	callTool(9, "add_to_cart", map[string]any{"dish_id": "D001", "quantity": 2}) // valid add
	callTool(10, "view_cart", map[string]any{})
	pvRes := callTool(11, "preview_order", map[string]any{"address_id": nil})

	var pv mcp.PreviewOrderOutput
	b, _ := json.Marshal(pvRes.StructuredContent)
	_ = json.Unmarshal(b, &pv)

	callTool(12, "place_order", map[string]any{"confirmation_id": pv.ConfirmationID}) // unapproved
	if demoSvc != nil && pv.ConfirmationID != "" {
		demoSvc.approve(pv.ConfirmationID)
	}
	ordRes := callTool(13, "place_order", map[string]any{"confirmation_id": pv.ConfirmationID})
	var ord mcp.PlaceOrderOutput
	b, _ = json.Marshal(ordRes.StructuredContent)
	_ = json.Unmarshal(b, &ord)
	if ord.OrderID != "" {
		callTool(14, "track_order", map[string]any{"order_id": ord.OrderID})
		callTool(15, "cancel_order", map[string]any{"order_id": ord.OrderID})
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
