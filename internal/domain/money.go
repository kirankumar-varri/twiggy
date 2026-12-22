package domain

import "fmt"

// Money stores monetary amounts in integer paise (1 INR = 100 paise).
type Money int64

const (
	PaisePerINR Money = 100

	PackagingFeePaise       Money = 2000   // INR 20 flat when cart has at least one item
	DeliveryFeePaise        Money = 3000   // INR 30 flat when subtotal < INR 500
	FreeDeliveryThreshold   Money = 50000  // INR 500
	HighValueThresholdPaise Money = 200000 // Strictly above INR 2,000 requires second ack
	GSTRatePercent          int64 = 5
)

// INR converts integer rupees to Money (paise).
func INR(rupees int64) Money {
	return Money(rupees) * PaisePerINR
}

// Paise wraps an int64 paise value as Money.
func Paise(p int64) Money {
	return Money(p)
}

// Int64 returns the raw integer paise amount.
func (m Money) Int64() int64 {
	return int64(m)
}

// FormatINR formats paise as a human-readable INR string without float arithmetic.
func (m Money) FormatINR() string {
	neg := m < 0
	abs := m
	if neg {
		abs = -abs
	}
	rs := abs / PaisePerINR
	ps := abs % PaisePerINR
	if neg {
		return fmt.Sprintf("-INR %d.%02d", rs, ps)
	}
	return fmt.Sprintf("INR %d.%02d", rs, ps)
}

// PriceBreakdown contains server-computed integer paise pricing components.
type PriceBreakdown struct {
	ItemsSubtotalPaise int64 `json:"items_subtotal_paise"`
	PackagingFeePaise  int64 `json:"packaging_fee_paise"`
	DeliveryFeePaise   int64 `json:"delivery_fee_paise"`
	TaxPaise           int64 `json:"tax_paise"`
	DiscountPaise      int64 `json:"discount_paise"`
	PayableTotalPaise  int64 `json:"payable_total_paise"`
}

// ComputePricing applies the authoritative server pricing formula using integer math only.
// tax_paise = round(items_subtotal_paise * 5 / 100) using half-up integer rounding.
func ComputePricing(itemsSubtotal Money) PriceBreakdown {
	if itemsSubtotal <= 0 {
		return PriceBreakdown{}
	}
	sub := int64(itemsSubtotal)
	packaging := int64(PackagingFeePaise)
	delivery := int64(0)
	if itemsSubtotal < FreeDeliveryThreshold {
		delivery = int64(DeliveryFeePaise)
	}
	tax := (sub*GSTRatePercent + 50) / 100
	discount := int64(0)
	payable := sub + packaging + delivery + tax - discount
	return PriceBreakdown{
		ItemsSubtotalPaise: sub,
		PackagingFeePaise:  packaging,
		DeliveryFeePaise:   delivery,
		TaxPaise:           tax,
		DiscountPaise:      discount,
		PayableTotalPaise:  payable,
	}
}

// IsHighValue reports whether a payable total strictly exceeds INR 2,000.
func IsHighValue(payableTotal Money) bool {
	return payableTotal > HighValueThresholdPaise
}
