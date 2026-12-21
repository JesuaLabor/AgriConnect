// Pure helpers for the supplier's My Products screen (unit tests in mobile/unit/myProducts.test.ts).
export const LOW_STOCK = 10;
export interface ProductForm { name: string; category: string; price: string; unit: string; stock: string; description: string }
interface Stocked { stockQuantity: number; paused?: boolean }

/** The first thing wrong with the form, in words, or '' (the server checks again: name, price above 0, stock not negative). */
export const productProblem = (f: ProductForm): string => {
  if (!f.name.trim()) return 'Enter the product name.';
  const price = Number(f.price);
  if (!f.price.trim() || !Number.isFinite(price) || price <= 0) return 'Enter a price above 0.';
  if (!f.unit.trim()) return 'Enter the unit you sell by, such as bag or liter.';
  const stock = Number(f.stock);
  if (!f.stock.trim() || !Number.isInteger(stock) || stock < 0) return 'Enter how many you have in stock as a whole number (0 or more).';
  return '';
};

export const stockSummary = (items: Stocked[]) => ({
  total: items.length,
  live: items.filter((p) => !p.paused).length,
  paused: items.filter((p) => p.paused).length,
  low: items.filter((p) => !p.paused && p.stockQuantity < LOW_STOCK).length,
});
