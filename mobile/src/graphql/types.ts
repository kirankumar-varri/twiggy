/**
 * Placeholder GraphQL types aligned 1:1 with ../graph/schema/schema.graphqls.
 * Overwrite by running `npm run codegen` once dependencies are installed.
 */

export type Time = string;

export type Diet = 'VEG' | 'JAIN' | 'EGG' | 'NONVEG';

export type ApprovalMode = 'EXPLICIT_APP' | 'PREVIEW_ID_ONLY';

export type AllergenStatus = 'VERIFIED' | 'UNKNOWN';

export type OrderStatus =
  | 'PLACED'
  | 'ACCEPTED'
  | 'PREPARING'
  | 'OUT_FOR_DELIVERY'
  | 'DELIVERED'
  | 'CANCELLED';

export type ErrorCode =
  | 'UNAUTHENTICATED'
  | 'FORBIDDEN'
  | 'NOT_FOUND'
  | 'VALIDATION_ERROR'
  | 'RATE_LIMITED'
  | 'RESTAURANT_CLOSED'
  | 'ALLERGEN_CONFLICT'
  | 'ALLERGEN_UNVERIFIED'
  | 'DIET_VIOLATION'
  | 'BUDGET_EXCEEDED'
  | 'HIGH_VALUE_ACK_REQUIRED'
  | 'CART_EMPTY'
  | 'CART_CHANGED'
  | 'CART_RESTAURANT_CONFLICT'
  | 'CART_LIMIT_EXCEEDED'
  | 'CONFIRMATION_REQUIRED'
  | 'CONFIRMATION_EXPIRED'
  | 'CONFIRMATION_INVALID'
  | 'ORDER_NOT_CANCELLABLE'
  | 'INTERNAL';

export const ALL_ERROR_CODES: readonly ErrorCode[] = [
  'UNAUTHENTICATED',
  'FORBIDDEN',
  'NOT_FOUND',
  'VALIDATION_ERROR',
  'RATE_LIMITED',
  'RESTAURANT_CLOSED',
  'ALLERGEN_CONFLICT',
  'ALLERGEN_UNVERIFIED',
  'DIET_VIOLATION',
  'BUDGET_EXCEEDED',
  'HIGH_VALUE_ACK_REQUIRED',
  'CART_EMPTY',
  'CART_CHANGED',
  'CART_RESTAURANT_CONFLICT',
  'CART_LIMIT_EXCEEDED',
  'CONFIRMATION_REQUIRED',
  'CONFIRMATION_EXPIRED',
  'CONFIRMATION_INVALID',
  'ORDER_NOT_CANCELLABLE',
  'INTERNAL',
] as const;

export interface DomainError {
  __typename: 'DomainError';
  code: ErrorCode;
  message: string;
  suggestion: string;
  retryable: boolean;
}

export interface PolicyViolation {
  __typename: 'PolicyViolation';
  code: ErrorCode;
  message: string;
  reasons: string[];
  suggestion: string;
}

export interface User {
  __typename: 'User';
  id: string;
  email: string;
  name: string;
  diet: Diet;
  allergens: string[];
  allergenProfileCompleted?: boolean;
  city: string;
  budgetPaise: number | null;
  approvalMode: ApprovalMode;
  createdAt: Time;
}

export interface AuthPayload {
  __typename: 'AuthPayload';
  token: string;
  refreshToken: string;
  expiresAt: Time;
  user: User;
}

export interface Address {
  __typename: 'Address';
  id: string;
  label: string;
  line1: string;
  city: string;
  lat: number | null;
  lng: number | null;
  isDefault: boolean;
}

export interface Restaurant {
  __typename: 'Restaurant';
  id: string;
  name: string;
  city: string;
  cuisine: string;
  untrustedDescription: string;
  descriptionFlagged: boolean;
  rating: number;
  openHours: string;
  isOpen: boolean;
  priceBand: number;
  etaMinutes: number;
  etaBasis: string;
}

export interface Dish {
  __typename: 'Dish';
  id: string;
  restaurantId: string;
  name: string;
  vegType: string;
  jainFriendly: boolean;
  spiceLevel: number;
  allergens: string[];
  allergenStatus: AllergenStatus;
  pricePaise: number;
  prepMinutes: number;
  rating: number;
  safe: boolean;
  unsafeReasons: string[];
}

export interface Menu {
  __typename: 'Menu';
  restaurant: Restaurant;
  dishes: Dish[];
}

export interface CartItem {
  __typename: 'CartItem';
  dishId: string;
  name: string;
  quantity: number;
  unitPricePaise: number;
  lineTotalPaise: number;
  safe: boolean;
  unsafeReasons: string[];
}

export interface PriceBreakdown {
  __typename: 'PriceBreakdown';
  itemsSubtotalPaise: number;
  packagingFeePaise: number;
  deliveryFeePaise: number;
  taxPaise: number;
  discountPaise: number;
  payableTotalPaise: number;
}

export interface Cart {
  __typename: 'Cart';
  id: string;
  restaurantId: string | null;
  restaurantName: string | null;
  restaurantOpen: boolean;
  revision: number;
  items: CartItem[];
  pricing: PriceBreakdown;
}

export interface OrderPreview {
  __typename: 'OrderPreview';
  confirmationId: string;
  cartId: string;
  cartRevision: number;
  restaurantId: string;
  restaurantName: string;
  addressLabel: string;
  items: CartItem[];
  pricing: PriceBreakdown;
  etaMinutes: number;
  etaBasis: string;
  highValue: boolean;
  state: string;
  expiresAt: Time;
}

export interface OrderEvent {
  __typename: 'OrderEvent';
  status: OrderStatus;
  note: string;
  occurredAt: Time;
}

export interface Order {
  __typename: 'Order';
  id: string;
  restaurantId: string;
  restaurantName: string;
  status: OrderStatus;
  items: CartItem[];
  pricing: PriceBreakdown;
  etaMinutes: number;
  etaBasis: string;
  cancellable: boolean;
  replayed: boolean;
  events: OrderEvent[];
  createdAt: Time;
}

export interface PersonalAccessToken {
  __typename: 'PersonalAccessToken';
  id: string;
  name: string;
  scopes: string[];
  lastUsedAt: Time | null;
  revokedAt: Time | null;
  createdAt: Time;
}

export interface CreatedToken {
  __typename: 'CreatedToken';
  token: PersonalAccessToken;
  secret: string;
}

export interface SearchRestaurantsInput {
  query?: string | null;
  city?: string | null;
  cuisine?: string | null;
  vegOnly?: boolean | null;
  jainOnly?: boolean | null;
  maxPricePaise?: number | null;
  minRating?: number | null;
  maxEtaMinutes?: number | null;
  openOnly?: boolean | null;
  minSpiceLevel?: number | null;
  limit?: number | null;
}

export interface UpdateProfileInput {
  name?: string | null;
  diet?: Diet | null;
  allergens?: string[] | null;
  city?: string | null;
  budgetPaise?: number | null;
}

export interface AddressInput {
  label: string;
  line1: string;
  city: string;
  lat?: number | null;
  lng?: number | null;
  isDefault?: boolean | null;
}

export type AddToCartResult = Cart | PolicyViolation;
export type UpdateCartItemResult = Cart | PolicyViolation;
export type PreviewOrderResult = OrderPreview | PolicyViolation;
export type PlaceOrderResult = Order | PolicyViolation;
export type ApproveOrderResult = OrderPreview | DomainError;
export type CancelOrderResult = Order | DomainError;
