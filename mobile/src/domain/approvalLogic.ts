import type { ErrorCode, Order, OrderPreview } from '../graphql/types.ts';
import { HIGH_VALUE_THRESHOLD_PAISE } from './format.ts';

export type ApprovalPhase =
  | 'idle'
  | 'ready'
  | 'awaiting_high_value_ack'
  | 'submitting'
  | 'ordered'
  | 'expired'
  | 'cart_changed'
  | 'error';

export interface ApprovalState {
  phase: ApprovalPhase;
  preview: OrderPreview | null;
  highValueRequired: boolean;
  highValueAcknowledged: boolean;
  inFlight: boolean;
  order: Order | null;
  errorCode: ErrorCode | null;
  errorMessage: string | null;
}

export function createInitialApprovalState(): ApprovalState {
  return {
    phase: 'idle',
    preview: null,
    highValueRequired: false,
    highValueAcknowledged: false,
    inFlight: false,
    order: null,
    errorCode: null,
    errorMessage: null,
  };
}

export function requiresHighValueAck(preview: OrderPreview): boolean {
  return preview.highValue || preview.pricing.payableTotalPaise > HIGH_VALUE_THRESHOLD_PAISE;
}

export function getRemainingExpiryMs(preview: OrderPreview | null, nowMs: number): number {
  if (!preview) return 0;
  const expiresMs = Date.parse(preview.expiresAt);
  if (!Number.isFinite(expiresMs)) return 0;
  return Math.max(0, expiresMs - nowMs);
}

export function isPreviewExpired(preview: OrderPreview | null, nowMs: number): boolean {
  if (!preview) return true;
  return getRemainingExpiryMs(preview, nowMs) <= 0;
}

export function canSubmitApproval(state: ApprovalState, nowMs: number): boolean {
  if (!state.preview) return false;
  if (state.inFlight || state.phase === 'submitting' || state.phase === 'ordered') return false;
  if (state.phase === 'expired' || state.phase === 'cart_changed') return false;
  if (isPreviewExpired(state.preview, nowMs)) return false;
  if (state.highValueRequired && !state.highValueAcknowledged) return false;
  return true;
}

export function loadPreview(preview: OrderPreview, nowMs: number): ApprovalState {
  const highValueRequired = requiresHighValueAck(preview);
  const expired = isPreviewExpired(preview, nowMs);
  return {
    phase: expired ? 'expired' : highValueRequired ? 'awaiting_high_value_ack' : 'ready',
    preview,
    highValueRequired,
    highValueAcknowledged: false,
    inFlight: false,
    order: null,
    errorCode: expired ? 'CONFIRMATION_EXPIRED' : null,
    errorMessage: expired ? 'Order preview expired. Please refresh.' : null,
  };
}

export function tickExpiry(state: ApprovalState, nowMs: number): ApprovalState {
  if (!state.preview) return state;
  if (state.phase === 'ordered' || state.phase === 'submitting' || state.phase === 'cart_changed') {
    return state;
  }
  if (isPreviewExpired(state.preview, nowMs)) {
    return {
      ...state,
      phase: 'expired',
      inFlight: false,
      errorCode: 'CONFIRMATION_EXPIRED',
      errorMessage: 'Order preview expired. Please refresh.',
    };
  }
  return state;
}

export function acknowledgeHighValue(state: ApprovalState, nowMs: number): ApprovalState {
  const checked = tickExpiry(state, nowMs);
  if (checked.phase === 'expired' || checked.phase === 'cart_changed' || checked.phase === 'ordered' || checked.inFlight) {
    return checked;
  }
  if (!checked.highValueRequired) return checked;
  return {
    ...checked,
    phase: 'ready',
    highValueAcknowledged: true,
    errorCode: null,
    errorMessage: null,
  };
}

/**
 * Transitions to submitting if and only if allowed (guards against double-tap,
 * expiry, missing >₹2,000 second step, and already-ordered state).
 */
export function beginApprovalSubmit(
  state: ApprovalState,
  nowMs: number,
): { state: ApprovalState; accepted: boolean } {
  const checked = tickExpiry(state, nowMs);
  if (!canSubmitApproval(checked, nowMs)) {
    if (checked.highValueRequired && !checked.highValueAcknowledged && checked.phase !== 'expired') {
      return {
        state: {
          ...checked,
          phase: 'awaiting_high_value_ack',
          errorCode: 'HIGH_VALUE_ACK_REQUIRED',
          errorMessage: 'Please complete the high-value acknowledgment first.',
        },
        accepted: false,
      };
    }
    return { state: checked, accepted: false };
  }
  return {
    state: {
      ...checked,
      phase: 'submitting',
      inFlight: true,
      errorCode: null,
      errorMessage: null,
    },
    accepted: true,
  };
}

/**
 * Marks the flow as ordered ONLY when the server returns a valid Order object.
 */
export function completeWithOrder(state: ApprovalState, order: Order | null | undefined): ApprovalState {
  if (!order || order.__typename !== 'Order' || !order.id) {
    return {
      ...state,
      phase: 'error',
      inFlight: false,
      order: null,
      errorCode: 'INTERNAL',
      errorMessage: 'Server did not return a confirmed order.',
    };
  }
  return {
    ...state,
    phase: 'ordered',
    inFlight: false,
    order,
    errorCode: null,
    errorMessage: null,
  };
}

export function failApprovalSubmit(
  state: ApprovalState,
  code: ErrorCode,
  message: string,
): ApprovalState {
  if (code === 'CONFIRMATION_EXPIRED') {
    return {
      ...state,
      phase: 'expired',
      inFlight: false,
      errorCode: code,
      errorMessage: message,
    };
  }
  if (code === 'CART_CHANGED') {
    return {
      ...state,
      phase: 'cart_changed',
      inFlight: false,
      errorCode: code,
      errorMessage: message,
    };
  }
  if (code === 'HIGH_VALUE_ACK_REQUIRED') {
    return {
      ...state,
      phase: 'awaiting_high_value_ack',
      highValueAcknowledged: false,
      inFlight: false,
      errorCode: code,
      errorMessage: message,
    };
  }
  return {
    ...state,
    phase: 'error',
    inFlight: false,
    errorCode: code,
    errorMessage: message,
  };
}
