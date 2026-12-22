/**
 * Pure mapping from backend chat stream events and tool names to warm,
 * plain-language status phrases. Contains no React Native imports so unit
 * tests can run directly under `node --test`.
 */

export const CHAT_STATUS_TEXT = {
  searching: 'Looking around nearby kitchens',
  menu: 'Reading the menu',
  allergens: 'Checking for your allergens',
  billing: 'Adding up your bill',
  approval: 'Waiting for your OK',
  tracking: 'Following your order',
} as const;

export type ChatStatusText = (typeof CHAT_STATUS_TEXT)[keyof typeof CHAT_STATUS_TEXT];

/**
 * Returns one plain-language phrase describing what is currently in progress.
 * Never leaks raw tool names or JSON payloads, and never claims an item or
 * order is safe, added, placed, or done before server confirmation.
 */
export function mapToolEventToStatusText(
  eventType?: string | null,
  toolName?: string | null,
): ChatStatusText {
  const normalizedEvent = (eventType ?? '').trim().toLowerCase();
  const normalizedTool = (toolName ?? '').trim().toLowerCase();

  if (normalizedEvent === 'approval_required') {
    return CHAT_STATUS_TEXT.approval;
  }

  if (normalizedEvent === 'order_tracking') {
    return CHAT_STATUS_TEXT.tracking;
  }

  switch (normalizedTool) {
    case 'search_restaurants':
      return CHAT_STATUS_TEXT.searching;
    case 'get_menu':
      return CHAT_STATUS_TEXT.menu;
    case 'add_to_cart':
    case 'view_cart':
    case 'update_cart_item':
    case 'clear_cart':
      return CHAT_STATUS_TEXT.allergens;
    case 'preview_order':
      return CHAT_STATUS_TEXT.billing;
    case 'approval_required':
      return CHAT_STATUS_TEXT.approval;
    case 'order_tracking':
    case 'track_order':
    case 'get_order':
    case 'list_orders':
      return CHAT_STATUS_TEXT.tracking;
    default:
      return CHAT_STATUS_TEXT.searching;
  }
}
