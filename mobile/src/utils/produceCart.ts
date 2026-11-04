export interface ProduceCartItem { id: string; cropName: string; farmerId?: string; farmerName: string; unit: string; pricePerUnit: number; quantity: number; maxQuantity: number }

const KEY = 'agriconnect_produce_cart';

export function loadProduceCart(): ProduceCartItem[] {
  try { const v = JSON.parse(localStorage.getItem(KEY) || '[]'); return Array.isArray(v) ? v : []; } catch { return []; }
}
export function saveProduceCart(items: ProduceCartItem[]): void {
  try { localStorage.setItem(KEY, JSON.stringify(items)); } catch { /* private mode: the cart lasts until the page closes */ }
}
/** Adds a crop (or raises its quantity, never above what the farmer has). */
export function addToProduceCart(item: ProduceCartItem): ProduceCartItem[] {
  const cart = loadProduceCart();
  const have = cart.find((c) => c.id === item.id);
  if (have) have.quantity = Math.min(item.maxQuantity, have.quantity + item.quantity);
  else cart.push({ ...item, quantity: Math.min(item.maxQuantity, item.quantity) });
  saveProduceCart(cart);
  return cart;
}
