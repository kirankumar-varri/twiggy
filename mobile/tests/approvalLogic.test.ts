import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import type { Order, OrderPreview } from '../src/graphql/types.ts';
import {
  acknowledgeHighValue,
  beginApprovalSubmit,
  canSubmitApproval,
  completeWithOrder,
  failApprovalSubmit,
  loadPreview,
  tickExpiry,
} from '../src/domain/approvalLogic.ts';

function makePreview(overrides: Partial<OrderPreview> = {}): OrderPreview {
  const payable = overrides.pricing?.payableTotalPaise ?? 35000;
  return {
    __typename: 'OrderPreview',
    confirmationId: 'cfm_1',
    cartId: 'cart_1',
    cartRevision: 3,
    restaurantId: 'R001',
    restaurantName: 'Chaat Hub 1',
    addressLabel: 'Home',
    items: [
      {
        __typename: 'CartItem',
        dishId: 'D0001',
        name: 'Plain Idli (Regular)',
        quantity: 2,
        unitPricePaise: 12000,
        lineTotalPaise: 24000,
        safe: true,
        unsafeReasons: [],
      },
    ],
    pricing: {
      __typename: 'PriceBreakdown',
      itemsSubtotalPaise: 24000,
      packagingFeePaise: 2000,
      deliveryFeePaise: 3000,
      taxPaise: 1200,
      discountPaise: 0,
      payableTotalPaise: payable,
    },
    etaMinutes: 26,
    etaBasis: 'address_coords',
    highValue: payable > 200000,
    state: 'PENDING',
    expiresAt: new Date(1_000_000 + 5 * 60_000).toISOString(),
    ...overrides,
  };
}

function makeOrder(): Order {
  return {
    __typename: 'Order',
    id: 'ord_99',
    restaurantId: 'R001',
    restaurantName: 'Chaat Hub 1',
    status: 'PLACED',
    items: [],
    pricing: makePreview().pricing,
    etaMinutes: 26,
    etaBasis: 'address_coords',
    cancellable: true,
    replayed: false,
    events: [],
    createdAt: new Date(1_000_000).toISOString(),
  };
}

describe('approvalLogic state machine', () => {
  it('disables submission after expiry', () => {
    const startMs = 1_000_000;
    const preview = makePreview({ expiresAt: new Date(startMs + 60_000).toISOString() });
    let state = loadPreview(preview, startMs);
    assert.equal(state.phase, 'ready');
    assert.equal(canSubmitApproval(state, startMs), true);

    const afterExpiry = startMs + 60_001;
    assert.equal(canSubmitApproval(state, afterExpiry), false);
    state = tickExpiry(state, afterExpiry);
    assert.equal(state.phase, 'expired');
    assert.equal(state.errorCode, 'CONFIRMATION_EXPIRED');

    const attempt = beginApprovalSubmit(state, afterExpiry);
    assert.equal(attempt.accepted, false);
    assert.equal(attempt.state.phase, 'expired');
  });

  it('prevents double-tap duplicate submissions', () => {
    const now = 1_000_000;
    const state = loadPreview(makePreview(), now);
    const first = beginApprovalSubmit(state, now);
    assert.equal(first.accepted, true);
    assert.equal(first.state.phase, 'submitting');
    assert.equal(first.state.inFlight, true);

    const second = beginApprovalSubmit(first.state, now);
    assert.equal(second.accepted, false);
    assert.equal(second.state.phase, 'submitting');
  });

  it('requires a second explicit step strictly above ₹2,000', () => {
    const now = 1_000_000;
    const boundary = makePreview({
      highValue: false,
      pricing: { ...makePreview().pricing, payableTotalPaise: 200000 },
    });
    assert.equal(loadPreview(boundary, now).phase, 'ready');

    const highValue = makePreview({
      highValue: true,
      pricing: { ...makePreview().pricing, payableTotalPaise: 200001 },
    });
    let state = loadPreview(highValue, now);
    assert.equal(state.phase, 'awaiting_high_value_ack');
    assert.equal(state.highValueRequired, true);
    assert.equal(canSubmitApproval(state, now), false);

    const blocked = beginApprovalSubmit(state, now);
    assert.equal(blocked.accepted, false);
    assert.equal(blocked.state.errorCode, 'HIGH_VALUE_ACK_REQUIRED');

    state = acknowledgeHighValue(state, now);
    assert.equal(state.phase, 'ready');
    assert.equal(state.highValueAcknowledged, true);
    assert.equal(canSubmitApproval(state, now), true);

    const allowed = beginApprovalSubmit(state, now);
    assert.equal(allowed.accepted, true);
  });

  it('never marks ordered until server returns a valid Order', () => {
    const now = 1_000_000;
    const submitting = beginApprovalSubmit(loadPreview(makePreview(), now), now).state;
    assert.notEqual(submitting.phase, 'ordered');
    assert.equal(submitting.order, null);

    const missingOrder = completeWithOrder(submitting, null);
    assert.equal(missingOrder.phase, 'error');
    assert.equal(missingOrder.order, null);

    const confirmed = completeWithOrder(submitting, makeOrder());
    assert.equal(confirmed.phase, 'ordered');
    assert.equal(confirmed.order?.id, 'ord_99');
  });

  it('transitions to cart_changed and expired on matching server errors', () => {
    const now = 1_000_000;
    const submitting = beginApprovalSubmit(loadPreview(makePreview(), now), now).state;

    const changed = failApprovalSubmit(submitting, 'CART_CHANGED', 'Cart updated.');
    assert.equal(changed.phase, 'cart_changed');
    assert.equal(changed.inFlight, false);
    assert.equal(canSubmitApproval(changed, now), false);

    const expired = failApprovalSubmit(submitting, 'CONFIRMATION_EXPIRED', 'Expired.');
    assert.equal(expired.phase, 'expired');
    assert.equal(expired.inFlight, false);
  });
});
