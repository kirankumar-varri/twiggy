/**
 * Display-only formatting helpers.
 * All authoritative pricing, tax, delivery fee, and policy calculations live exclusively on the server.
 */

export const HIGH_VALUE_THRESHOLD_PAISE = 200000;

export function formatPaise(paise: number): string {
  const safeInt = Number.isFinite(paise) ? Math.trunc(paise) : 0;
  const sign = safeInt < 0 ? '-' : '';
  const abs = Math.abs(safeInt);
  const rupees = Math.floor(abs / 100);
  const rem = abs % 100;
  const rupeesFormatted = formatIndianInteger(rupees);
  const paiseFormatted = String(rem).padStart(2, '0');
  return `${sign}₹${rupeesFormatted}.${paiseFormatted}`;
}

export function formatIndianInteger(value: number): string {
  const str = String(Math.abs(Math.trunc(value)));
  if (str.length <= 3) return str;
  const lastThree = str.slice(-3);
  const rest = str.slice(0, -3);
  const grouped = rest.replace(/\B(?=(\d{2})+(?!\d))/g, ',');
  return `${grouped},${lastThree}`;
}

export function formatEtaBasis(etaBasis: string): string {
  if (etaBasis === 'address_coords') {
    return 'From saved address';
  }
  if (etaBasis === 'city_fallback') {
    return 'City estimate';
  }
  return etaBasis || 'Estimated';
}

export function formatCountdown(remainingMs: number): string {
  const totalSeconds = Math.max(0, Math.ceil(remainingMs / 1000));
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}:${String(seconds).padStart(2, '0')}`;
}

export function formatOrderStatus(status: string): string {
  switch (status) {
    case 'PLACED':
      return 'Placed';
    case 'ACCEPTED':
      return 'Accepted';
    case 'PREPARING':
      return 'Preparing';
    case 'OUT_FOR_DELIVERY':
      return 'Out for delivery';
    case 'DELIVERED':
      return 'Delivered';
    case 'CANCELLED':
      return 'Cancelled';
    default:
      return status;
  }
}

export function formatDietLabel(diet: string): string {
  switch (diet) {
    case 'VEG':
      return 'Vegetarian';
    case 'JAIN':
      return 'Jain';
    case 'EGG':
      return 'Eggitarian';
    case 'NONVEG':
      return 'Non-Vegetarian';
    default:
      return diet;
  }
}
