package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kirankumar-varri/twiggy/graph/resolver"
	"github.com/kirankumar-varri/twiggy/internal/agent"
	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	"github.com/kirankumar-varri/twiggy/internal/mcp"
)

func mapDomainErr(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.DomainError
	if errors.As(err, &de) {
		return &mcp.ToolError{
			Code:       mcp.ErrorCode(de.Code),
			Message:    de.Message,
			Suggestion: de.Suggestion,
			Retryable:  de.Retryable,
		}
	}
	return err
}

func toAuthPrincipal(p mcp.Principal) auth.Principal {
	scopes := make([]string, len(p.Scopes))
	copy(scopes, p.Scopes)
	return auth.Principal{
		UserID:       p.UserID,
		Kind:         domain.PrincipalKind(p.Kind),
		Scopes:       scopes,
		ApprovalMode: domain.ApprovalMode(p.ApprovalMode),
	}
}

func toMCPPrincipal(p auth.Principal) mcp.Principal {
	scopes := make([]string, len(p.Scopes))
	copy(scopes, p.Scopes)
	return mcp.Principal{
		UserID:       p.UserID,
		Kind:         mcp.PrincipalKind(p.Kind),
		Scopes:       scopes,
		ApprovalMode: mcp.ApprovalMode(p.ApprovalMode),
	}
}

type mcpAuthAdapter struct {
	auth auth.Authenticator
}

func (a mcpAuthAdapter) Authenticate(ctx context.Context, rawToken string) (mcp.Principal, error) {
	p, err := a.auth.Authenticate(ctx, rawToken)
	if err != nil {
		return mcp.Principal{}, err
	}
	return toMCPPrincipal(p), nil
}

type mcpCommerceAdapter struct {
	api resolver.CommerceAPI
}

func (a mcpCommerceAdapter) SearchRestaurants(ctx context.Context, p mcp.Principal, in mcp.SearchRestaurantsInput) (mcp.SearchRestaurantsOutput, error) {
	var cin commerce.SearchRestaurantsInput
	if in.Query != nil {
		cin.Query = *in.Query
	}
	if in.City != nil {
		cin.City = *in.City
	}
	if in.Cuisine != nil {
		cin.Cuisine = *in.Cuisine
	}
	cin.VegOnly = in.VegOnly
	cin.JainOnly = in.JainOnly
	cin.MaxPricePaise = in.MaxPricePaise
	cin.MinRating = in.MinRating
	cin.MaxETAMinutes = in.MaxETAMinutes
	cin.OpenOnly = in.OpenOnly
	cin.MinSpiceLevel = in.MinSpiceLevel
	if in.Limit > 0 {
		l := in.Limit
		cin.Limit = &l
	}

	out, err := a.api.SearchRestaurants(ctx, toAuthPrincipal(p), cin)
	if err != nil {
		return mcp.SearchRestaurantsOutput{}, mapDomainErr(err)
	}
	items := make([]mcp.RestaurantSummary, 0, len(out.Restaurants))
	for _, r := range out.Restaurants {
		items = append(items, mcp.RestaurantSummary{
			ID:                 r.ID,
			Name:               r.Name,
			City:               r.City,
			Cuisine:            r.Cuisine,
			Rating:             r.Rating,
			IsOpen:             r.IsOpen,
			PriceBand:          r.PriceBand,
			ETAMinutes:         r.ETAMinutes,
			ETABasis:           r.ETABasis,
			UntrustedText:      r.UntrustedText,
			DescriptionFlagged: r.DescriptionFlagged,
		})
	}
	return mcp.SearchRestaurantsOutput{
		Restaurants:   items,
		TotalReturned: out.TotalReturned,
	}, nil
}

func (a mcpCommerceAdapter) GetMenu(ctx context.Context, p mcp.Principal, in mcp.GetMenuInput) (mcp.GetMenuOutput, error) {
	out, err := a.api.GetMenu(ctx, toAuthPrincipal(p), commerce.GetMenuInput{
		RestaurantID:  in.RestaurantID,
		IncludeUnsafe: in.IncludeUnsafe,
	})
	if err != nil {
		return mcp.GetMenuOutput{}, mapDomainErr(err)
	}
	dishes := make([]mcp.DishSummary, 0, len(out.Dishes))
	for _, d := range out.Dishes {
		dishes = append(dishes, mcp.DishSummary{
			ID:             d.ID,
			Name:           d.Name,
			VegType:        string(d.VegType),
			JainFriendly:   d.JainFriendly,
			SpiceLevel:     d.SpiceLevel,
			Allergens:      d.Allergens,
			AllergenStatus: string(d.AllergenStatus),
			PricePaise:     d.PricePaise,
			PrepMinutes:    d.PrepMinutes,
			Rating:         d.Rating,
			Safe:           d.Safe,
			UnsafeReasons:  d.UnsafeReasons,
		})
	}
	return mcp.GetMenuOutput{
		RestaurantID:          out.RestaurantID,
		RestaurantName:        out.RestaurantName,
		IsOpen:                out.IsOpen,
		UntrustedText:         out.UntrustedText,
		DescriptionFlagged:    out.DescriptionFlagged,
		HiddenCount:           out.HiddenCount,
		HiddenUnverifiedCount: out.HiddenUnverifiedCount,
		Dishes:                dishes,
	}, nil
}

func (a mcpCommerceAdapter) AddToCart(ctx context.Context, p mcp.Principal, in mcp.AddToCartInput) (mcp.CartOutput, error) {
	c, err := a.api.AddToCart(ctx, toAuthPrincipal(p), commerce.AddToCartInput{
		DishID:   in.DishID,
		Quantity: in.Quantity,
	})
	if err != nil {
		return mcp.CartOutput{}, mapDomainErr(err)
	}
	return toMCPCart(c), nil
}

func (a mcpCommerceAdapter) ViewCart(ctx context.Context, p mcp.Principal) (mcp.CartOutput, error) {
	c, err := a.api.ViewCart(ctx, toAuthPrincipal(p))
	if err != nil {
		return mcp.CartOutput{}, mapDomainErr(err)
	}
	return toMCPCart(c), nil
}

func (a mcpCommerceAdapter) PreviewOrder(ctx context.Context, p mcp.Principal, in mcp.PreviewOrderInput) (mcp.PreviewOrderOutput, error) {
	var addrID string
	if in.AddressID != nil {
		addrID = *in.AddressID
	}
	pv, err := a.api.PreviewOrder(ctx, toAuthPrincipal(p), commerce.PreviewOrderInput{AddressID: addrID})
	if err != nil {
		return mcp.PreviewOrderOutput{}, mapDomainErr(err)
	}
	return mcp.PreviewOrderOutput{
		ConfirmationID: pv.ConfirmationID,
		CartID:         pv.CartID,
		CartRevision:   pv.CartRevision,
		RestaurantID:   pv.RestaurantID,
		RestaurantName: pv.RestaurantName,
		AddressLabel:   pv.AddressLabel,
		Items:          toMCPCartItems(pv.Items),
		Pricing:        toMCPPricing(pv.Pricing),
		ETAMinutes:     pv.ETAMinutes,
		ETABasis:       pv.ETABasis,
		HighValue:      pv.HighValue,
		State:          string(pv.State),
		ExpiresAt:      pv.ExpiresAt.UTC().Format(time.RFC3339),
	}, nil
}

func (a mcpCommerceAdapter) PlaceOrder(ctx context.Context, p mcp.Principal, in mcp.PlaceOrderInput) (mcp.PlaceOrderOutput, error) {
	ord, err := a.api.PlaceOrder(ctx, toAuthPrincipal(p), commerce.PlaceOrderInput{
		ConfirmationID:       in.ConfirmationID,
		AcknowledgeHighValue: in.AcknowledgeHighValue,
	})
	if err != nil {
		return mcp.PlaceOrderOutput{}, mapDomainErr(err)
	}
	return mcp.PlaceOrderOutput{
		OrderID:        ord.OrderID,
		RestaurantID:   ord.RestaurantID,
		RestaurantName: ord.RestaurantName,
		Status:         string(ord.Status),
		Items:          toMCPCartItems(ord.Items),
		Pricing:        toMCPPricing(ord.Pricing),
		ETAMinutes:     ord.ETAMinutes,
		ETABasis:       ord.ETABasis,
		Cancellable:    ord.Cancellable,
		Replayed:       ord.Replayed,
		CreatedAt:      ord.CreatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func (a mcpCommerceAdapter) TrackOrder(ctx context.Context, p mcp.Principal, in mcp.TrackOrderInput) (mcp.TrackOrderOutput, error) {
	ord, err := a.api.TrackOrder(ctx, toAuthPrincipal(p), commerce.TrackOrderInput{OrderID: in.OrderID})
	if err != nil {
		return mcp.TrackOrderOutput{}, mapDomainErr(err)
	}
	return mcp.TrackOrderOutput{
		OrderID:        ord.OrderID,
		RestaurantID:   ord.RestaurantID,
		RestaurantName: ord.RestaurantName,
		Status:         string(ord.Status),
		ETAMinutes:     ord.ETAMinutes,
		ETABasis:       ord.ETABasis,
		Cancellable:    ord.Cancellable,
		Events:         toMCPEvents(ord.Events),
		Pricing:        toMCPPricing(ord.Pricing),
	}, nil
}

func (a mcpCommerceAdapter) CancelOrder(ctx context.Context, p mcp.Principal, in mcp.CancelOrderInput) (mcp.CancelOrderOutput, error) {
	out, err := a.api.CancelOrder(ctx, toAuthPrincipal(p), commerce.CancelOrderInput{OrderID: in.OrderID})
	if err != nil {
		return mcp.CancelOrderOutput{}, mapDomainErr(err)
	}
	return mcp.CancelOrderOutput{
		OrderID:     out.OrderID,
		Status:      string(out.Status),
		Cancellable: out.Cancellable,
		Events:      toMCPEvents(out.Events),
	}, nil
}

func (a mcpCommerceAdapter) ReadProfile(ctx context.Context, p mcp.Principal) (mcp.ProfileResource, error) {
	u, err := a.api.GetUser(ctx, toAuthPrincipal(p))
	if err != nil {
		return mcp.ProfileResource{}, mapDomainErr(err)
	}
	var budget int64
	if u.BudgetPaise != nil {
		budget = *u.BudgetPaise
	}
	return mcp.ProfileResource{
		UserID:       u.ID,
		Kind:         p.Kind,
		City:         u.City,
		Diet:         string(u.Diet),
		Jain:         u.Diet == domain.DietJain,
		Allergens:    u.Allergens,
		BudgetPaise:  budget,
		ApprovalMode: mcp.ApprovalMode(u.ApprovalMode),
	}, nil
}

func (a mcpCommerceAdapter) ReadActiveOrders(ctx context.Context, p mcp.Principal) (mcp.ActiveOrdersResource, error) {
	orders, err := a.api.ListOrders(ctx, toAuthPrincipal(p), 20)
	if err != nil {
		return mcp.ActiveOrdersResource{}, err
	}
	items := make([]mcp.ActiveOrderSummary, 0, len(orders))
	for _, o := range orders {
		if o.Status == domain.OrderStatusDelivered || o.Status == domain.OrderStatusCancelled {
			continue
		}
		items = append(items, mcp.ActiveOrderSummary{
			OrderID:        o.OrderID,
			RestaurantID:   o.RestaurantID,
			RestaurantName: o.RestaurantName,
			Status:         string(o.Status),
			ETAMinutes:     o.ETAMinutes,
			ETABasis:       o.ETABasis,
			Cancellable:    o.Cancellable,
			Pricing:        toMCPPricing(o.Pricing),
			CreatedAt:      o.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return mcp.ActiveOrdersResource{Orders: items}, nil
}

func toMCPCart(c domain.Cart) mcp.CartOutput {
	return mcp.CartOutput{
		CartID:         c.CartID,
		RestaurantID:   c.RestaurantID,
		RestaurantName: c.RestaurantName,
		RestaurantOpen: c.RestaurantOpen,
		Revision:       c.Revision,
		Items:          toMCPCartItems(c.Items),
		Pricing:        toMCPPricing(c.Pricing),
	}
}

func toMCPCartItems(items []domain.CartItem) []mcp.CartItem {
	out := make([]mcp.CartItem, 0, len(items))
	for _, it := range items {
		reasons := it.UnsafeReasons
		if reasons == nil {
			reasons = []string{}
		}
		out = append(out, mcp.CartItem{
			DishID:         it.DishID,
			Name:           it.Name,
			Quantity:       it.Quantity,
			UnitPricePaise: int64(it.UnitPricePaise),
			LineTotalPaise: int64(it.LineTotalPaise),
			Safe:           it.Safe,
			UnsafeReasons:  reasons,
		})
	}
	return out
}

func toMCPPricing(pr domain.PriceBreakdown) mcp.Pricing {
	return mcp.Pricing{
		ItemsSubtotalPaise: int64(pr.ItemsSubtotalPaise),
		PackagingFeePaise:  int64(pr.PackagingFeePaise),
		DeliveryFeePaise:   int64(pr.DeliveryFeePaise),
		TaxPaise:           int64(pr.TaxPaise),
		DiscountPaise:      int64(pr.DiscountPaise),
		PayableTotalPaise:  int64(pr.PayableTotalPaise),
	}
}

func toMCPEvents(events []domain.OrderEvent) []mcp.OrderEvent {
	out := make([]mcp.OrderEvent, 0, len(events))
	for _, ev := range events {
		out = append(out, mcp.OrderEvent{
			Status:     string(ev.Status),
			Note:       ev.Note,
			OccurredAt: ev.OccurredAt.UTC().Format(time.RFC3339),
		})
	}
	return out
}

// --- Agent runtime -> In-memory MCP client adapter ---

type inMemoryAgentMCPAdapter struct {
	client *mcp.InMemoryClient
}

func (a inMemoryAgentMCPAdapter) ListTools(ctx context.Context) ([]agent.ToolSpec, error) {
	defs, err := a.client.ListTools(ctx)
	if err != nil {
		return nil, err
	}
	specs := make([]agent.ToolSpec, 0, len(defs))
	for _, d := range defs {
		raw, _ := json.Marshal(d.InputSchema)
		specs = append(specs, agent.ToolSpec{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  raw,
		})
	}
	return specs, nil
}

func (a inMemoryAgentMCPAdapter) CallTool(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	var parsed any = map[string]any{}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &parsed); err != nil {
			return nil, fmt.Errorf("invalid tool args json: %w", err)
		}
	}
	res, err := a.client.CallTool(ctx, name, parsed)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if res.IsError {
		var te agent.ToolError
		if err := json.Unmarshal(raw, &te); err == nil && te.Code != "" {
			return nil, &te
		}
		return nil, &agent.ToolError{
			Code:       "INTERNAL",
			Message:    "tool call failed",
			Suggestion: "Retry or pick another option.",
		}
	}
	return raw, nil
}

type runtimeApprovalAdapter struct {
	api       resolver.CommerceAPI
	principal auth.Principal
}

func (a runtimeApprovalAdapter) RecordApproval(ctx context.Context, userID, confirmationID string, highValueAck bool) error {
	if userID != a.principal.UserID {
		return domain.NewError(domain.ErrForbidden, "approval principal mismatch")
	}
	if !a.principal.HasScope(auth.ScopeOrderPlace) {
		return domain.NewError(domain.ErrForbidden, "token lacks order:place scope for approval")
	}
	_, err := a.api.ApproveOrder(ctx, a.principal, confirmationID, approval.ChannelRuntime, highValueAck)
	return err
}

func newAgentStreamHandler(deps *serverDeps, provider agent.Provider, sessions agent.SessionStore, allowedHosts, allowedOrigins []string) http.Handler {
	adapter := mcpCommerceAdapter{api: deps.api}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if provider == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"code":    "INTERNAL",
				"message": "GEMINI_API_KEY is not configured",
			})
			return
		}
		hdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(hdr, "Bearer ") {
			w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy"`)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "UNAUTHENTICATED", "message": "missing bearer token"})
			return
		}
		rawTok := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
		p, err := deps.authStore.Authenticate(r.Context(), rawTok)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy"`)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "UNAUTHENTICATED", "message": "invalid or expired token"})
			return
		}

		// Each authenticated user turn runs through a dedicated in-memory MCP client bound to that Principal.
		inMemClient := mcp.NewInMemoryClient(
			toMCPPrincipal(p),
			adapter,
			mcp.WithResourceReader(adapter),
			mcp.WithAllowedHosts(allowedHosts),
			mcp.WithAllowedOrigins(allowedOrigins),
		)
		defer func() { _ = inMemClient.Close() }()
		rt, err := agent.NewRuntime(agent.RuntimeConfig{
			Provider: provider,
			MCP:      inMemoryAgentMCPAdapter{client: inMemClient},
			Sessions: sessions,
			Approver: runtimeApprovalAdapter{api: deps.api, principal: p},
		})
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "INTERNAL", "message": "failed to initialize runtime"})
			return
		}

		sse := &agent.SSEHandler{
			Runtime:      rt,
			Authenticate: func(_ *http.Request) (string, error) { return p.UserID, nil },
			PingInterval: 15 * time.Second,
		}
		sse.ServeHTTP(w, r)
	})
}
