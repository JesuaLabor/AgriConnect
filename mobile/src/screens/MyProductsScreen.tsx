import React, { useEffect, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { api, getImageUrl } from '../api';
import { errorMessage } from '../api/community';
import { useAuth } from '../contexts/AuthContext';
import { useOffline } from '../contexts/OfflineContext';
import type { SupplyProduct } from '../types/app';
import { Sheet } from '../components/Sheet';
import { ConfirmSheet } from '../components/ConfirmSheet';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';
import { CATEGORIES } from './SupplyStoreScreen';
import { LOW_STOCK, productProblem, stockSummary, type ProductForm } from '../utils/myProducts';
import './pf.css';

const EMPTY: ProductForm = { name: '', category: 'fertilizer', price: '', unit: 'bag', stock: '', description: '' };
const catLabel = (k: string) => CATEGORIES.find((c) => c.key === k)?.label ?? k;

/** A supplier's own products on the phone (the web's My Products): add, change, pause or resume, delete. Online only. */
export const MyProductsScreen: React.FC = () => {
  const { user } = useAuth();
  const { isOnline } = useOffline();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const [items, setItems] = useState<SupplyProduct[] | null>(null);
  const [failed, setFailed] = useState('');
  const [editing, setEditing] = useState<SupplyProduct | 'new' | null>(params.get('add') ? 'new' : null);
  const [removing, setRemoving] = useState<SupplyProduct | null>(null);
  const [busy, setBusy] = useState('');
  const [msg, setMsg] = useState('');

  const load = () => { setFailed(''); api.listMySupply().then(setItems).catch((e) => setFailed(errorMessage(e, 'Could not load your products.'))); };
  useEffect(() => { if (user?.role === 'supplier') load(); }, [user?.role]);

  if (user?.role !== 'supplier') {
    return (
      <div>
        <div className="top-bar"><div className="top-bar-title">My Products</div></div>
        <div className="scroll-content"><div className="empty-card" role="status"><div className="empty-title">This screen is for supplier accounts.</div></div></div>
      </div>
    );
  }

  const togglePause = async (p: SupplyProduct) => {
    setBusy(p.id); setMsg('');
    try {
      const saved = await api.updateSupplyProduct(p.id, { paused: !p.paused });
      setItems((l) => (l || []).map((x) => (x.id === p.id ? { ...x, ...saved } : x)));
      setMsg(saved.paused ? `${p.name} is paused. Buyers cannot see or order it.` : `${p.name} is back in the store.`);
    } catch (e) { setMsg(errorMessage(e, 'Could not change it. Try again.')); } finally { setBusy(''); }
  };

  const remove = async () => {
    if (!removing) return;
    setBusy(removing.id);
    try {
      await api.deleteSupplyProduct(removing.id);
      setItems((l) => (l || []).filter((x) => x.id !== removing.id));
      setMsg(`${removing.name} was deleted.`);
      setRemoving(null);
    } catch (e) { setMsg(errorMessage(e, 'Could not delete it. Try again.')); setRemoving(null); } finally { setBusy(''); }
  };

  const closeForm = (saved?: SupplyProduct) => {
    if (saved) {
      setItems((l) => { const rest = (l || []).filter((x) => x.id !== saved.id); return [saved, ...rest]; });
      setMsg(`${saved.name} was saved.`);
    }
    setEditing(null);
    if (params.get('add')) setParams({}, { replace: true });
  };

  const sum = stockSummary(items || []);
  return (
    <div>
      <div className="top-bar">
        <div className="top-bar-title">My Products</div>
        <button className="btn-action" disabled={!isOnline} onClick={() => setEditing('new')}>+ Add</button>
      </div>
      <div className="scroll-content">
        {!isOnline && <p className="pf-note pf-note--warn" role="status">You are offline. Changes need a connection.</p>}
        <div aria-live="polite">{msg && <p className="pf-note">{msg}</p>}</div>
        {failed && <div className="pf-note pf-note--bad" role="alert">{failed} <button className="pf-link" onClick={load}>Try again</button></div>}
        {!items && !failed && <Spinner />}
        {items && items.length > 0 && (
          <p className="pf-meta">{sum.total} products · {sum.live} in the store{sum.paused ? ` · ${sum.paused} paused` : ''}{sum.low ? ` · ${sum.low} low on stock (under ${LOW_STOCK})` : ''}</p>
        )}
        {items && items.length === 0 && (
          <div className="empty-card"><div className="empty-title">No products yet</div><div className="empty-desc">Add what you sell so farmers and buyers can order it.</div></div>
        )}
        {(items || []).map((p) => {
          const img = p.images?.[0] || p.imageUrl;
          return (
            <article key={p.id} className="pf-card" aria-label={p.name}>
              <div style={{ display: 'flex', gap: 12, minWidth: 0 }}>
                {img ? <img src={getImageUrl(img)} alt="" loading="lazy" style={{ width: 64, height: 64, objectFit: 'cover', borderRadius: 12, flex: 'none' }} />
                  : <span aria-hidden="true" style={{ width: 64, height: 64, borderRadius: 12, background: 'var(--color-border)', display: 'grid', placeItems: 'center', flex: 'none' }}><Icon name="package" /></span>}
                <div style={{ minWidth: 0 }}>
                  <h2 className="pf-title">{p.name}</h2>
                  <p className="pf-meta">₱{p.price.toLocaleString()} / {p.unit} · {catLabel(p.category)}</p>
                  <p className="pf-meta">{p.stockQuantity > 0 ? `${p.stockQuantity} in stock` : 'Out of stock'}{p.stockQuantity > 0 && p.stockQuantity < LOW_STOCK ? ' (low)' : ''}{p.paused ? ' · Paused: hidden from the store' : ''}</p>
                </div>
              </div>
              <div className="pf-actions">
                <button className="btn-action" disabled={!isOnline || !!busy} onClick={() => setEditing(p)}><Icon name="edit" /> Change</button>
                <button className="btn-action" disabled={!isOnline || !!busy} aria-pressed={!!p.paused} onClick={() => togglePause(p)}>
                  {busy === p.id ? <Spinner size={16} /> : <Icon name={p.paused ? 'refresh' : 'pause'} />} {p.paused ? 'Resume' : 'Pause'}
                </button>
                <button className="btn-action" disabled={!isOnline || !!busy} onClick={() => setRemoving(p)}><Icon name="trash" /> Delete</button>
              </div>
            </article>
          );
        })}
        <button className="pf-link" onClick={() => navigate('/supply')}>See the store as buyers see it</button>
      </div>
      {editing && <ProductSheet product={editing === 'new' ? null : editing} onClose={closeForm} />}
      {removing && (
        <ConfirmSheet title="Delete this product?" text={`${removing.name} will be removed from the store. Old orders keep their details. This cannot be undone. To hide it for a while, use Pause instead.`}
          confirmLabel="Delete product" busy={busy === removing.id} onConfirm={remove} onClose={() => setRemoving(null)} />
      )}
    </div>
  );
};

/** Add or change one product. A photo is uploaded first; if that fails nothing is saved and the reason is shown. */
const ProductSheet: React.FC<{ product: SupplyProduct | null; onClose: (saved?: SupplyProduct) => void }> = ({ product, onClose }) => {
  const [f, setF] = useState<ProductForm>(product
    ? { name: product.name, category: product.category, price: String(product.price), unit: product.unit, stock: String(product.stockQuantity), description: product.description || '' }
    : EMPTY);
  const [photo, setPhoto] = useState<File | null>(null);
  const [preview, setPreview] = useState('');
  const [err, setErr] = useState('');
  const [saving, setSaving] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  useEffect(() => () => { if (preview) URL.revokeObjectURL(preview); }, [preview]);

  const set = (k: keyof ProductForm) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setF({ ...f, [k]: e.target.value });
  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    const problem = productProblem(f);
    if (problem) { setErr(problem); return; }
    setSaving(true); setErr('');
    try {
      let images = product?.images;
      if (photo) images = [(await api.uploadImage(photo, photo.name)).url];
      const body = { name: f.name.trim(), category: f.category, price: Number(f.price), unit: f.unit.trim(), stockQuantity: Number(f.stock), description: f.description.trim(), ...(images ? { images } : {}) };
      const saved = product ? await api.updateSupplyProduct(product.id, body) : await api.createSupplyProduct(body);
      onClose(saved);
    } catch (e2) {
      setErr(errorMessage(e2, 'Could not save. Check your connection and try again.'));
    } finally { setSaving(false); }
  };

  const shown = preview || (product?.images?.[0] ? getImageUrl(product.images[0]) : '');
  return (
    <Sheet title={product ? 'Change product' : 'Add a product'} onClose={() => onClose()}>
      <form onSubmit={save} noValidate style={{ padding: '0 16px 16px' }}>
        <div className="pf-field"><label className="label" htmlFor="mp-name">Name</label><input id="mp-name" className="input" maxLength={120} value={f.name} onChange={set('name')} /></div>
        <div className="pf-field"><label className="label" htmlFor="mp-cat">Category</label>
          <select id="mp-cat" className="input" value={f.category} onChange={set('category')}>
            {CATEGORIES.filter((c) => c.key !== 'All').map((c) => <option key={c.key} value={c.key}>{c.label}</option>)}
          </select></div>
        <div className="pf-row" style={{ marginTop: 0 }}>
          <div className="pf-field" style={{ flex: '1 1 120px' }}><label className="label" htmlFor="mp-price">Price (₱)</label><input id="mp-price" className="input" inputMode="decimal" value={f.price} onChange={set('price')} /></div>
          <div className="pf-field" style={{ flex: '1 1 100px' }}><label className="label" htmlFor="mp-unit">Per (unit)</label><input id="mp-unit" className="input" maxLength={20} value={f.unit} onChange={set('unit')} /></div>
          <div className="pf-field" style={{ flex: '1 1 100px' }}><label className="label" htmlFor="mp-stock">In stock</label><input id="mp-stock" className="input" inputMode="numeric" value={f.stock} onChange={set('stock')} /></div>
        </div>
        <div className="pf-field"><label className="label" htmlFor="mp-desc">Description (optional)</label><textarea id="mp-desc" className="input" rows={3} maxLength={1000} value={f.description} onChange={set('description')} /></div>
        <div className="pf-field">
          <input ref={fileRef} id="mp-photo" type="file" accept="image/*" hidden onChange={(e) => { const file = e.target.files?.[0]; if (file) { setPhoto(file); setPreview(URL.createObjectURL(file)); } }} />
          {shown && <img src={shown} alt="Product photo" style={{ width: 96, height: 96, objectFit: 'cover', borderRadius: 12, display: 'block', marginBottom: 8 }} />}
          <button type="button" className="btn btn-secondary" onClick={() => fileRef.current?.click()}><Icon name="camera" /> {shown ? 'Change photo' : 'Add a photo'}</button>
        </div>
        <div aria-live="assertive">{err && <p className="pf-note pf-note--bad">{err}</p>}</div>
        <button type="submit" className="btn btn-primary" disabled={saving}>{saving ? <Spinner size={20} /> : product ? 'Save changes' : 'Add to the store'}</button>
      </form>
    </Sheet>
  );
};
