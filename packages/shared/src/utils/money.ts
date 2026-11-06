/** Money is integer centavos everywhere; this is the only place it becomes text. */
export const peso = (centavos: number): string =>
  `${centavos < 0 ? '-' : ''}₱${(Math.abs(centavos) / 100).toLocaleString('en-PH', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

/** Pesos typed by a person ("5,000", "2500.5") to centavos, without float arithmetic; null when it is not an amount. */
export const toCentavos = (input: string): number | null => {
  const m = /^(\d{1,12})(?:\.(\d{1,2}))?$/.exec(input.replace(/[,\s₱]/g, ''));
  return m ? Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0') || 0) : null;
};

/** Centavos as the plain number of pesos for an input box ("5000" or "2500.50"). */
export const pesoInput = (centavos: number): string => (centavos % 100 === 0 ? String(centavos / 100) : (centavos / 100).toFixed(2));
