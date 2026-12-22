import type { ErrorCode } from '../graphql/types.ts';

export interface ErrorPresentation {
  code: ErrorCode;
  title: string;
  message: string;
  recoveryAction: string;
  recoveryRoute?: '/(auth)/login' | '/(tabs)' | '/(tabs)/cart' | '/checkout' | '/profile';
  retryable: boolean;
}

/**
 * Exhaustive mapping for all 20 canonical domain error codes defined in ADR 0003 D6.
 */
export const ERROR_MAP: Record<ErrorCode, ErrorPresentation> = {
  UNAUTHENTICATED: {
    code: 'UNAUTHENTICATED',
    title: 'Session expired',
    message: 'Your session is no longer valid. Please sign in again to continue.',
    recoveryAction: 'Sign in again',
    recoveryRoute: '/(auth)/login',
    retryable: false,
  },
  FORBIDDEN: {
    code: 'FORBIDDEN',
    title: 'Action not allowed',
    message: 'Your account does not have permission to perform this action.',
    recoveryAction: 'Return to browsing',
    recoveryRoute: '/(tabs)',
    retryable: false,
  },
  NOT_FOUND: {
    code: 'NOT_FOUND',
    title: 'Not found',
    message: 'We could not find the restaurant, dish, or order you requested.',
    recoveryAction: 'Go back and refresh',
    recoveryRoute: '/(tabs)',
    retryable: false,
  },
  VALIDATION_ERROR: {
    code: 'VALIDATION_ERROR',
    title: 'Check your input',
    message: 'One or more fields are invalid. Please review and try again.',
    recoveryAction: 'Review entered values',
    retryable: false,
  },
  RATE_LIMITED: {
    code: 'RATE_LIMITED',
    title: 'Too many requests',
    message: 'You are moving a little fast. Please wait a moment and retry.',
    recoveryAction: 'Wait a few seconds and retry',
    retryable: true,
  },
  RESTAURANT_CLOSED: {
    code: 'RESTAURANT_CLOSED',
    title: 'Restaurant is closed',
    message: 'This restaurant is currently closed and cannot accept new orders.',
    recoveryAction: 'Choose an open restaurant',
    recoveryRoute: '/(tabs)',
    retryable: false,
  },
  ALLERGEN_CONFLICT: {
    code: 'ALLERGEN_CONFLICT',
    title: 'Allergen conflict',
    message: 'This dish conflicts with an allergen listed in your profile and was blocked for your safety.',
    recoveryAction: 'Pick a safe alternative or review your profile allergens',
    recoveryRoute: '/profile',
    retryable: false,
  },
  ALLERGEN_UNVERIFIED: {
    code: 'ALLERGEN_UNVERIFIED',
    title: 'Allergens not verified',
    message: 'Because you have allergens in your profile, dishes with unverified allergen data cannot be ordered.',
    recoveryAction: 'Choose a dish with verified allergen info',
    retryable: false,
  },
  DIET_VIOLATION: {
    code: 'DIET_VIOLATION',
    title: 'Outside your diet preference',
    message: 'This dish does not match your saved diet setting (including strict Jain rules when selected).',
    recoveryAction: 'Choose a matching dish or update your diet in Profile',
    recoveryRoute: '/profile',
    retryable: false,
  },
  BUDGET_EXCEEDED: {
    code: 'BUDGET_EXCEEDED',
    title: 'Over your budget limit',
    message: 'The payable total (incl. packaging, delivery & 5% GST) exceeds your configured budget.',
    recoveryAction: 'Remove an item or update your budget in Profile',
    recoveryRoute: '/(tabs)/cart',
    retryable: false,
  },
  HIGH_VALUE_ACK_REQUIRED: {
    code: 'HIGH_VALUE_ACK_REQUIRED',
    title: 'Extra confirmation needed',
    message: 'Orders strictly above ₹2,000 require a second explicit acknowledgment before placing.',
    recoveryAction: 'Confirm the high-value acknowledgment step to continue',
    recoveryRoute: '/checkout',
    retryable: false,
  },
  CART_EMPTY: {
    code: 'CART_EMPTY',
    title: 'Your cart is empty',
    message: 'Add at least one safe dish before previewing or placing an order.',
    recoveryAction: 'Browse restaurants',
    recoveryRoute: '/(tabs)',
    retryable: false,
  },
  CART_CHANGED: {
    code: 'CART_CHANGED',
    title: 'Cart updated',
    message: 'Your cart changed after the last preview. Review the updated summary before approving.',
    recoveryAction: 'Refresh order preview',
    recoveryRoute: '/checkout',
    retryable: true,
  },
  CART_RESTAURANT_CONFLICT: {
    code: 'CART_RESTAURANT_CONFLICT',
    title: 'Different restaurant in cart',
    message: 'A cart can only contain dishes from one restaurant at a time.',
    recoveryAction: 'Clear your cart or finish ordering from the current restaurant',
    recoveryRoute: '/(tabs)/cart',
    retryable: false,
  },
  CART_LIMIT_EXCEEDED: {
    code: 'CART_LIMIT_EXCEEDED',
    title: 'Cart item limit reached',
    message: 'This quantity exceeds the maximum allowed per cart or item.',
    recoveryAction: 'Reduce item quantities in your cart',
    recoveryRoute: '/(tabs)/cart',
    retryable: false,
  },
  CONFIRMATION_REQUIRED: {
    code: 'CONFIRMATION_REQUIRED',
    title: 'Approval required',
    message: 'Please review the order preview and explicitly approve before the order can be placed.',
    recoveryAction: 'Review and approve order',
    recoveryRoute: '/checkout',
    retryable: false,
  },
  CONFIRMATION_EXPIRED: {
    code: 'CONFIRMATION_EXPIRED',
    title: 'Approval expired',
    message: 'This order preview expired after 5 minutes. Refresh the preview to get current pricing and ETA.',
    recoveryAction: 'Refresh order preview',
    recoveryRoute: '/checkout',
    retryable: true,
  },
  CONFIRMATION_INVALID: {
    code: 'CONFIRMATION_INVALID',
    title: 'Approval no longer valid',
    message: 'This confirmation token is invalid or has already been used.',
    recoveryAction: 'Create a fresh order preview',
    recoveryRoute: '/checkout',
    retryable: false,
  },
  ORDER_NOT_CANCELLABLE: {
    code: 'ORDER_NOT_CANCELLABLE',
    title: 'Cannot cancel order',
    message: 'This order has progressed past the cancellation window.',
    recoveryAction: 'Track order status for updates',
    retryable: false,
  },
  INTERNAL: {
    code: 'INTERNAL',
    title: 'Something went wrong',
    message: 'We hit an unexpected server error. No payment or unintended action was taken.',
    recoveryAction: 'Please try again shortly',
    retryable: true,
  },
};

export function getErrorPresentation(code: ErrorCode | string | undefined, serverMessage?: string): ErrorPresentation {
  const mapped = code && code in ERROR_MAP ? ERROR_MAP[code as ErrorCode] : ERROR_MAP.INTERNAL;
  const trimmed = serverMessage?.trim();
  return {
    ...mapped,
    message: trimmed && trimmed.length > 0 ? trimmed : mapped.message,
  };
}

export function getApiNotConfiguredPresentation(): ErrorPresentation {
  return {
    code: 'INTERNAL',
    title: 'API not configured',
    message: 'Backend endpoint is missing. Set EXPO_PUBLIC_API_URL before connecting.',
    recoveryAction: 'Configure EXPO_PUBLIC_API_URL and reload',
    retryable: false,
  };
}

export function getOfflineErrorPresentation(
  mode: 'read' | 'write',
  detail?: string,
): ErrorPresentation {
  if (mode === 'write') {
    return {
      code: 'INTERNAL',
      title: 'You are offline',
      message: detail ?? 'This action requires a live connection to the server. Reconnect and try again.',
      recoveryAction: 'Retry when online',
      retryable: true,
    };
  }
  return {
    code: 'INTERNAL',
    title: 'Offline mode',
    message: detail ?? 'Could not reach the server. Showing cached data where available.',
    recoveryAction: 'Retry connection',
    retryable: true,
  };
}
