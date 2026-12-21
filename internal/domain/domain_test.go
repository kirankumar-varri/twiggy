package domain

import "testing"

func TestComputePricing(t *testing.T) {
	tests := []struct {
		name     string
		subtotal Money
		want     PriceBreakdown
	}{
		{
			name:     "empty cart",
			subtotal: 0,
			want:     PriceBreakdown{},
		},
		{
			name:     "below free delivery threshold (D0001 example)",
			subtotal: 34300,
			want: PriceBreakdown{
				ItemsSubtotalPaise: 34300,
				PackagingFeePaise:  2000,
				DeliveryFeePaise:   3000,
				TaxPaise:           1715,
				DiscountPaise:      0,
				PayableTotalPaise:  41015,
			},
		},
		{
			name:     "exact free delivery threshold INR 500",
			subtotal: 50000,
			want: PriceBreakdown{
				ItemsSubtotalPaise: 50000,
				PackagingFeePaise:  2000,
				DeliveryFeePaise:   0,
				TaxPaise:           2500,
				DiscountPaise:      0,
				PayableTotalPaise:  54500,
			},
		},
		{
			name:     "just below free delivery threshold",
			subtotal: 49999,
			want: PriceBreakdown{
				ItemsSubtotalPaise: 49999,
				PackagingFeePaise:  2000,
				DeliveryFeePaise:   3000,
				TaxPaise:           2500, // (49999*5 + 50)/100 = 2500.45 -> 2500
				DiscountPaise:      0,
				PayableTotalPaise:  57499,
			},
		},
		{
			name:     "half-up GST rounding",
			subtotal: 1010, // 5% = 50.5 -> 51
			want: PriceBreakdown{
				ItemsSubtotalPaise: 1010,
				PackagingFeePaise:  2000,
				DeliveryFeePaise:   3000,
				TaxPaise:           51,
				DiscountPaise:      0,
				PayableTotalPaise:  6061,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComputePricing(tc.subtotal)
			if got != tc.want {
				t.Fatalf("ComputePricing(%d) = %+v, want %+v", tc.subtotal, got, tc.want)
			}
		})
	}
}

func TestHighValueBoundary(t *testing.T) {
	if IsHighValue(200000) {
		t.Fatal("200000 paise (exact INR 2000) must not be high value")
	}
	if !IsHighValue(200001) {
		t.Fatal("200001 paise (> INR 2000) must be high value")
	}
}

func TestFormatINR(t *testing.T) {
	if got := INR(300).FormatINR(); got != "INR 300.00" {
		t.Fatalf("got %q", got)
	}
	if got := Paise(41015).FormatINR(); got != "INR 410.15" {
		t.Fatalf("got %q", got)
	}
	if got := Paise(-505).FormatINR(); got != "-INR 5.05" {
		t.Fatalf("got %q", got)
	}
}

func TestAllErrorCodesAndStatuses(t *testing.T) {
	if len(AllErrorCodes) != 20 {
		t.Fatalf("expected 20 canonical error codes, got %d", len(AllErrorCodes))
	}
	seen := make(map[ErrorCode]bool, len(AllErrorCodes))
	for _, code := range AllErrorCodes {
		if seen[code] {
			t.Fatalf("duplicate error code: %s", code)
		}
		seen[code] = true
		err := NewError(code, "test")
		if err.HTTPStatus() < 400 || err.HTTPStatus() > 599 {
			t.Fatalf("code %s produced invalid HTTP status %d", code, err.HTTPStatus())
		}
		if err.Suggestion == "" {
			t.Fatalf("code %s missing suggestion", code)
		}
		unwrapped, ok := AsDomainError(err)
		if !ok || unwrapped.Code != code {
			t.Fatalf("AsDomainError failed for %s", code)
		}
	}
}

func TestOrderStatusCanCancel(t *testing.T) {
	if !OrderStatusPlaced.CanCancel() || !OrderStatusAccepted.CanCancel() || !OrderStatusPreparing.CanCancel() {
		t.Fatal("expected pre-dispatch statuses to be cancellable")
	}
	if OrderStatusOutForDelivery.CanCancel() || OrderStatusDelivered.CanCancel() || OrderStatusCancelled.CanCancel() {
		t.Fatal("expected dispatched/terminal statuses not to be cancellable")
	}
}
