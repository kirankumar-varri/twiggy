package resolver

import (
	"context"
	"strings"

	"github.com/kirankumar-varri/twiggy/graph/model"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func requirePrincipal(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFromContext(ctx)
	if !ok || p.UserID == "" {
		return auth.Principal{}, domain.NewError(domain.ErrUnauthenticated, "authentication required")
	}
	return p, nil
}

func requireScope(ctx context.Context, scope string) (auth.Principal, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	if !p.HasScope(scope) {
		return auth.Principal{}, domain.NewError(domain.ErrForbidden, "insufficient token scope: "+scope)
	}
	return p, nil
}

func requireInteractiveSession(ctx context.Context) (auth.Principal, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	raw, ok := auth.RawTokenFromContext(ctx)
	if p.Kind != auth.PrincipalUser || !ok || !strings.HasPrefix(raw, auth.TokenPrefixSession) {
		return auth.Principal{}, domain.NewError(domain.ErrForbidden, "this action requires an interactive app session")
	}
	return p, nil
}

func toModelUser(u domain.User) *model.User {
	var budget *int
	if u.BudgetPaise != nil {
		b := int(*u.BudgetPaise)
		budget = &b
	}
	allergens := u.Allergens
	if allergens == nil {
		allergens = []string{}
	}
	return &model.User{
		ID:                       u.ID,
		Email:                    u.Email,
		Name:                     u.Name,
		Diet:                     model.Diet(u.Diet),
		Allergens:                allergens,
		AllergenProfileCompleted: u.AllergenProfileCompleted,
		City:                     u.City,
		BudgetPaise:              budget,
		ApprovalMode:             toModelApprovalMode(u.ApprovalMode),
		CreatedAt:                u.CreatedAt,
	}
}

func toModelApprovalMode(m domain.ApprovalMode) model.ApprovalMode {
	if m == domain.ApprovalModePreviewIDOnly {
		return model.ApprovalModePreviewIDOnly
	}
	return model.ApprovalModeExplicitApp
}

func fromModelApprovalMode(m model.ApprovalMode) auth.ApprovalMode {
	if m == model.ApprovalModePreviewIDOnly {
		return auth.ApprovalModePreviewIDOnly
	}
	return auth.ApprovalModeExplicitApp
}

func toModelAuthPayload(s auth.SessionPayload) *model.AuthPayload {
	return &model.AuthPayload{
		Token:        s.Token,
		RefreshToken: s.RefreshToken,
		ExpiresAt:    s.ExpiresAt,
		User:         toModelUser(s.User),
	}
}

func toModelAddress(a domain.Address) *model.Address {
	return &model.Address{
		ID:        a.ID,
		Label:     a.Label,
		Line1:     a.Line1,
		City:      a.City,
		Lat:       a.Lat,
		Lng:       a.Lng,
		IsDefault: a.IsDefault,
	}
}

func toModelPricing(p domain.PriceBreakdown) *model.PriceBreakdown {
	return &model.PriceBreakdown{
		ItemsSubtotalPaise: int(p.ItemsSubtotalPaise),
		PackagingFeePaise:  int(p.PackagingFeePaise),
		DeliveryFeePaise:   int(p.DeliveryFeePaise),
		TaxPaise:           int(p.TaxPaise),
		DiscountPaise:      int(p.DiscountPaise),
		PayableTotalPaise:  int(p.PayableTotalPaise),
	}
}

func toModelCartItems(items []domain.CartItem) []*model.CartItem {
	out := make([]*model.CartItem, len(items))
	for i, it := range items {
		reasons := it.UnsafeReasons
		if reasons == nil {
			reasons = []string{}
		}
		out[i] = &model.CartItem{
			DishID:         it.DishID,
			Name:           it.Name,
			Quantity:       it.Quantity,
			UnitPricePaise: int(it.UnitPricePaise),
			LineTotalPaise: int(it.LineTotalPaise),
			Safe:           it.Safe,
			UnsafeReasons:  reasons,
		}
	}
	return out
}

func toModelCart(c domain.Cart) *model.Cart {
	return &model.Cart{
		ID:             c.CartID,
		RestaurantID:   c.RestaurantID,
		RestaurantName: c.RestaurantName,
		RestaurantOpen: c.RestaurantOpen,
		Revision:       c.Revision,
		Items:          toModelCartItems(c.Items),
		Pricing:        toModelPricing(c.Pricing),
	}
}

func toModelPreview(p domain.OrderPreview) *model.OrderPreview {
	return &model.OrderPreview{
		ConfirmationID: p.ConfirmationID,
		CartID:         p.CartID,
		CartRevision:   p.CartRevision,
		RestaurantID:   p.RestaurantID,
		RestaurantName: p.RestaurantName,
		AddressLabel:   p.AddressLabel,
		Items:          toModelCartItems(p.Items),
		Pricing:        toModelPricing(p.Pricing),
		EtaMinutes:     p.ETAMinutes,
		EtaBasis:       p.ETABasis,
		HighValue:      p.HighValue,
		State:          string(p.State),
		ExpiresAt:      p.ExpiresAt,
	}
}

func toModelOrderEvents(events []domain.OrderEvent) []*model.OrderEvent {
	out := make([]*model.OrderEvent, len(events))
	for i, ev := range events {
		out[i] = &model.OrderEvent{
			Status:     model.OrderStatus(ev.Status),
			Note:       ev.Note,
			OccurredAt: ev.OccurredAt,
		}
	}
	return out
}

func toModelOrder(o domain.Order) *model.Order {
	return &model.Order{
		ID:             o.OrderID,
		RestaurantID:   o.RestaurantID,
		RestaurantName: o.RestaurantName,
		Status:         model.OrderStatus(o.Status),
		Items:          toModelCartItems(o.Items),
		Pricing:        toModelPricing(o.Pricing),
		EtaMinutes:     o.ETAMinutes,
		EtaBasis:       o.ETABasis,
		Cancellable:    o.Cancellable,
		Replayed:       o.Replayed,
		Events:         toModelOrderEvents(o.Events),
		CreatedAt:      o.CreatedAt,
	}
}

func toModelPAT(m auth.TokenMeta) *model.PersonalAccessToken {
	scopes := m.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return &model.PersonalAccessToken{
		ID:         m.ID,
		Name:       m.Name,
		Scopes:     scopes,
		LastUsedAt: m.LastUsedAt,
		RevokedAt:  m.RevokedAt,
		CreatedAt:  m.CreatedAt,
	}
}

func toModelPolicyViolation(de *domain.DomainError) *model.PolicyViolation {
	reasons := de.Reasons
	if reasons == nil {
		reasons = []string{}
	}
	return &model.PolicyViolation{
		Code:       model.ErrorCode(de.Code),
		Message:    de.Message,
		Reasons:    reasons,
		Suggestion: de.Suggestion,
	}
}

func toModelDomainError(de *domain.DomainError) *model.DomainError {
	return &model.DomainError{
		Code:       model.ErrorCode(de.Code),
		Message:    de.Message,
		Suggestion: de.Suggestion,
		Retryable:  de.Retryable,
	}
}

func isPolicyUnionError(code domain.ErrorCode) bool {
	switch code {
	case domain.ErrAllergenConflict,
		domain.ErrAllergenUnverified,
		domain.ErrDietViolation,
		domain.ErrBudgetExceeded,
		domain.ErrHighValueAckRequired,
		domain.ErrRestaurantClosed,
		domain.ErrCartEmpty,
		domain.ErrCartChanged,
		domain.ErrCartRestaurantConflict,
		domain.ErrCartLimitExceeded,
		domain.ErrConfirmationRequired,
		domain.ErrConfirmationExpired,
		domain.ErrConfirmationInvalid,
		domain.ErrOrderNotCancellable,
		domain.ErrValidation,
		domain.ErrNotFound:
		return true
	default:
		return false
	}
}

func fromModelSearchInput(in *model.SearchRestaurantsInput) commerce.SearchRestaurantsInput {
	if in == nil {
		return commerce.SearchRestaurantsInput{}
	}
	out := commerce.SearchRestaurantsInput{
		VegOnly:       in.VegOnly,
		JainOnly:      in.JainOnly,
		MinRating:     in.MinRating,
		MaxETAMinutes: in.MaxEtaMinutes,
		OpenOnly:      in.OpenOnly,
		MinSpiceLevel: in.MinSpiceLevel,
		Limit:         in.Limit,
	}
	if in.Query != nil {
		out.Query = *in.Query
	}
	if in.City != nil {
		out.City = *in.City
	}
	if in.Cuisine != nil {
		out.Cuisine = *in.Cuisine
	}
	if in.MaxPricePaise != nil {
		v := int64(*in.MaxPricePaise)
		out.MaxPricePaise = &v
	}
	return out
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefBool(p *bool) bool {
	if p == nil {
		return false
	}
	return *p
}
