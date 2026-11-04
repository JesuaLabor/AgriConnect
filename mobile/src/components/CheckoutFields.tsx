import React from 'react';

export type ProducePay = 'cod' | 'gcash' | 'maya' | 'bank_transfer';
export interface CheckoutValues { deliveryMethod: 'delivery' | 'pickup'; address: string; phone: string; payment: ProducePay }

const PAY: { id: ProducePay; label: string }[] = [
  { id: 'cod', label: 'Cash (on delivery or pickup)' }, { id: 'gcash', label: 'GCash' }, { id: 'maya', label: 'Maya' }, { id: 'bank_transfer', label: 'Bank transfer' },
];

const phoneOk = (p: string) => /^(\+?63|0)9\d{9}$/.test(p.replace(/[\s-]/g, ''));

/** Returns an error sentence, or '' when the values can be sent. */
export function checkoutProblem(v: CheckoutValues): string {
  if (v.deliveryMethod === 'delivery' && !v.address.trim()) return 'Enter the delivery address.';
  if (!phoneOk(v.phone)) return 'Enter a mobile number like 0917 123 4567.';
  return '';
}

/** Delivery or pickup, address, phone and payment method: shared by "order now" and the cart. */
export const CheckoutFields: React.FC<{ value: CheckoutValues; onChange: (v: CheckoutValues) => void }> = ({ value, onChange }) => {
  const set = (p: Partial<CheckoutValues>) => onChange({ ...value, ...p });
  return (
    <>
      <fieldset className="field" style={{ border: 0, padding: 0 }}>
        <legend className="label">How do you want it?</legend>
        {(['delivery', 'pickup'] as const).map((m) => (
          <label key={m} style={{ display: 'block', padding: '6px 0' }}>
            <input type="radio" name="co-method" checked={value.deliveryMethod === m} onChange={() => set({ deliveryMethod: m })} /> {m === 'delivery' ? 'Delivery (the farmer quotes a fee)' : 'Pickup at the farm'}
          </label>
        ))}
      </fieldset>
      {value.deliveryMethod === 'delivery' && (
        <div className="field">
          <label className="label" htmlFor="co-address">Delivery address</label>
          <textarea id="co-address" className="input input-textarea" rows={2} value={value.address} onChange={(e) => set({ address: e.target.value })} />
        </div>
      )}
      <div className="field">
        <label className="label" htmlFor="co-phone">Your mobile number</label>
        <input id="co-phone" className="input" type="tel" inputMode="tel" autoComplete="tel" value={value.phone} onChange={(e) => set({ phone: e.target.value })} />
      </div>
      <fieldset className="field" style={{ border: 0, padding: 0 }}>
        <legend className="label">How will you pay?</legend>
        {PAY.map((p) => (
          <label key={p.id} style={{ display: 'block', padding: '6px 0' }}>
            <input type="radio" name="co-pay" checked={value.payment === p.id} onChange={() => set({ payment: p.id })} /> {p.label}
          </label>
        ))}
      </fieldset>
    </>
  );
};

export const orderMessage = (v: CheckoutValues, note: string): string =>
  `Phone: ${v.phone.trim()} • ${v.deliveryMethod === 'delivery' ? `Delivery to ${v.address.trim()}` : 'Pickup at the farm'}${note.trim() ? ` • ${note.trim()}` : ''}`;
