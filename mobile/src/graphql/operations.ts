/**
 * GraphQL operation documents aligned 1:1 with ../graph/schema/schema.graphqls.
 * Kept as plain string constants so graphql-codegen and zero-dep tests can both consume them.
 */

const USER_FIELDS = `
  __typename
  id
  email
  name
  diet
  allergens
  allergenProfileCompleted
  city
  budgetPaise
  approvalMode
  createdAt
`;

const ADDRESS_FIELDS = `
  __typename
  id
  label
  line1
  city
  lat
  lng
  isDefault
`;

const RESTAURANT_FIELDS = `
  __typename
  id
  name
  city
  cuisine
  untrustedDescription
  descriptionFlagged
  rating
  openHours
  isOpen
  priceBand
  etaMinutes
  etaBasis
`;

const DISH_FIELDS = `
  __typename
  id
  restaurantId
  name
  vegType
  jainFriendly
  spiceLevel
  allergens
  allergenStatus
  pricePaise
  prepMinutes
  rating
  safe
  unsafeReasons
`;

const PRICE_BREAKDOWN_FIELDS = `
  itemsSubtotalPaise
  packagingFeePaise
  deliveryFeePaise
  taxPaise
  payableTotalPaise
`;

const CART_ITEM_FIELDS = `
  dishId
  name
  quantity
  unitPricePaise
  lineTotalPaise
  safe
  unsafeReasons
`;

const ORDER_ITEM_SUMMARY_FIELDS = `
  dishId
  name
  quantity
  lineTotalPaise
`;

const CART_FIELDS = `
  __typename
  id
  restaurantId
  restaurantName
  restaurantOpen
  revision
  items {
    ${CART_ITEM_FIELDS}
  }
  pricing {
    ${PRICE_BREAKDOWN_FIELDS}
  }
`;

const POLICY_VIOLATION_FIELDS = `
  __typename
  code
  message
  reasons
  suggestion
`;

const DOMAIN_ERROR_FIELDS = `
  __typename
  code
  message
  suggestion
  retryable
`;

const ORDER_PREVIEW_FIELDS = `
  __typename
  confirmationId
  cartRevision
  restaurantName
  addressLabel
  items {
    ${ORDER_ITEM_SUMMARY_FIELDS}
  }
  pricing {
    ${PRICE_BREAKDOWN_FIELDS}
  }
  etaMinutes
  etaBasis
  highValue
  state
  expiresAt
`;

const ORDER_MUTATION_FIELDS = `
  __typename
  id
  restaurantName
  status
  items {
    ${ORDER_ITEM_SUMMARY_FIELDS}
  }
  pricing {
    ${PRICE_BREAKDOWN_FIELDS}
  }
  etaMinutes
  etaBasis
  cancellable
  replayed
  createdAt
`;

const ORDER_FIELDS = `
  __typename
  id
  restaurantId
  restaurantName
  status
  items {
    ${ORDER_ITEM_SUMMARY_FIELDS}
  }
  pricing {
    ${PRICE_BREAKDOWN_FIELDS}
  }
  etaMinutes
  etaBasis
  cancellable
  replayed
  events {
    status
    note
    occurredAt
  }
  createdAt
`;

const PAT_FIELDS = `
  __typename
  id
  name
  scopes
  lastUsedAt
  revokedAt
  createdAt
`;

export const OPERATIONS = {
  Me: `
    query Me {
      me {
        ${USER_FIELDS}
      }
    }
  `,
  Addresses: `
    query Addresses {
      addresses {
        ${ADDRESS_FIELDS}
      }
    }
  `,
  SearchRestaurants: `
    query SearchRestaurants($input: SearchRestaurantsInput) {
      searchRestaurants(input: $input) {
        ${RESTAURANT_FIELDS}
      }
    }
  `,
  Menu: `
    query Menu($restaurantId: ID!, $includeUnsafe: Boolean) {
      menu(restaurantId: $restaurantId, includeUnsafe: $includeUnsafe) {
        __typename
        restaurant {
          ${RESTAURANT_FIELDS}
        }
        dishes {
          ${DISH_FIELDS}
        }
      }
    }
  `,
  Cart: `
    query Cart {
      cart {
        ${CART_FIELDS}
      }
    }
  `,
  Orders: `
    query Orders($limit: Int) {
      orders(limit: $limit) {
        ${ORDER_FIELDS}
      }
    }
  `,
  Order: `
    query Order($id: ID!) {
      order(id: $id) {
        ${ORDER_FIELDS}
      }
    }
  `,
  PersonalAccessTokens: `
    query PersonalAccessTokens {
      personalAccessTokens {
        ${PAT_FIELDS}
      }
    }
  `,
  SignUp: `
    mutation SignUp($email: String!, $password: String!, $name: String!, $city: String!) {
      signUp(email: $email, password: $password, name: $name, city: $city) {
        __typename
        token
        refreshToken
        expiresAt
        user {
          ${USER_FIELDS}
        }
      }
    }
  `,
  SignIn: `
    mutation SignIn($email: String!, $password: String!) {
      signIn(email: $email, password: $password) {
        __typename
        token
        refreshToken
        expiresAt
        user {
          ${USER_FIELDS}
        }
      }
    }
  `,
  RefreshSession: `
    mutation RefreshSession($refreshToken: String!) {
      refreshSession(refreshToken: $refreshToken) {
        __typename
        token
        refreshToken
        expiresAt
        user {
          ${USER_FIELDS}
        }
      }
    }
  `,
  SignOut: `
    mutation SignOut {
      signOut
    }
  `,
  UpdateProfile: `
    mutation UpdateProfile($input: UpdateProfileInput!) {
      updateProfile(input: $input) {
        ${USER_FIELDS}
      }
    }
  `,
  SetApprovalMode: `
    mutation SetApprovalMode($mode: ApprovalMode!) {
      setApprovalMode(mode: $mode) {
        ${USER_FIELDS}
      }
    }
  `,
  UpsertAddress: `
    mutation UpsertAddress($id: ID, $input: AddressInput!) {
      upsertAddress(id: $id, input: $input) {
        ${ADDRESS_FIELDS}
      }
    }
  `,
  DeleteAddress: `
    mutation DeleteAddress($id: ID!) {
      deleteAddress(id: $id)
    }
  `,
  AddToCart: `
    mutation AddToCart($dishId: ID!, $quantity: Int!) {
      addToCart(dishId: $dishId, quantity: $quantity) {
        ... on Cart {
          ${CART_FIELDS}
        }
        ... on PolicyViolation {
          ${POLICY_VIOLATION_FIELDS}
        }
      }
    }
  `,
  UpdateCartItem: `
    mutation UpdateCartItem($dishId: ID!, $quantity: Int!) {
      updateCartItem(dishId: $dishId, quantity: $quantity) {
        ... on Cart {
          ${CART_FIELDS}
        }
        ... on PolicyViolation {
          ${POLICY_VIOLATION_FIELDS}
        }
      }
    }
  `,
  ClearCart: `
    mutation ClearCart {
      clearCart {
        ${CART_FIELDS}
      }
    }
  `,
  PreviewOrder: `
    mutation PreviewOrder($addressId: ID) {
      previewOrder(addressId: $addressId) {
        ... on OrderPreview {
          ${ORDER_PREVIEW_FIELDS}
        }
        ... on PolicyViolation {
          ${POLICY_VIOLATION_FIELDS}
        }
      }
    }
  `,
  ApproveOrder: `
    mutation ApproveOrder($confirmationId: ID!, $acknowledgeHighValue: Boolean) {
      approveOrder(confirmationId: $confirmationId, acknowledgeHighValue: $acknowledgeHighValue) {
        ... on OrderPreview {
          ${ORDER_PREVIEW_FIELDS}
        }
        ... on DomainError {
          ${DOMAIN_ERROR_FIELDS}
        }
      }
    }
  `,
  PlaceOrder: `
    mutation PlaceOrder($confirmationId: ID!, $acknowledgeHighValue: Boolean) {
      placeOrder(confirmationId: $confirmationId, acknowledgeHighValue: $acknowledgeHighValue) {
        ... on Order {
          ${ORDER_MUTATION_FIELDS}
        }
        ... on PolicyViolation {
          ${POLICY_VIOLATION_FIELDS}
        }
      }
    }
  `,
  CancelOrder: `
    mutation CancelOrder($orderId: ID!) {
      cancelOrder(orderId: $orderId) {
        ... on Order {
          ${ORDER_MUTATION_FIELDS}
        }
        ... on DomainError {
          ${DOMAIN_ERROR_FIELDS}
        }
      }
    }
  `,
  CreatePersonalAccessToken: `
    mutation CreatePersonalAccessToken($name: String!, $scopes: [String!]) {
      createPersonalAccessToken(name: $name, scopes: $scopes) {
        __typename
        token {
          ${PAT_FIELDS}
        }
        secret
      }
    }
  `,
  RevokePersonalAccessToken: `
    mutation RevokePersonalAccessToken($id: ID!) {
      revokePersonalAccessToken(id: $id)
    }
  `,
} as const;

export type OperationName = keyof typeof OPERATIONS;
