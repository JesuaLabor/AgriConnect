import React, { useState, useEffect, useRef } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { CheckoutFields, checkoutProblem, orderMessage, type CheckoutValues } from '../components/CheckoutFields';
import { addToProduceCart } from '../utils/produceCart';
import { MessageButton } from '../components/MessageButton';
import { Sheet } from '../components/Sheet';
import { Gallery } from '../components/Gallery';
import { isPurchaser } from '../utils/access';
import { api, getImageUrl } from '../api';
import { db, slimListing, type CachedProduceListing } from '../db/db';
import { useAuth } from '../contexts/AuthContext';
import { isNoAnswer } from '../utils/offlineQueue';
import { useOffline } from '../contexts/OfflineContext';
import { Spinner } from '../components/Spinner';
import { Icon } from '../components/Icon';

const categories = ['All', 'Grains & Cereals', 'Vegetables', 'Fruits', 'Root Crops', 'Livestock & Poultry'];

export const MarketplaceScreen: React.FC = () => {
  const { user } = useAuth();
  const { isOnline, enqueueOfflineItem } = useOffline();
  const navigate = useNavigate();
  const { id: routeId } = useParams();
  const [listings, setListings] = useState<CachedProduceListing[]>([]);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState('');
  const [selectedCategory, setSelectedCategory] = useState('All');
  const [showFilters, setShowFilters] = useState(false);
  const [place, setPlace] = useState('');
  const [minPrice, setMinPrice] = useState('');
  const [maxPrice, setMaxPrice] = useState('');
  const filtered = Boolean(place || minPrice || maxPrice);
  const [seller, setSeller] = useState<Awaited<ReturnType<typeof api.getSellerPublic>> | null>(null);

  // Purchase modal (for Buyers)
  const [selectedItem, setSelectedItem] = useState<CachedProduceListing | null>(null);
  const [purchaseQty, setPurchaseQty] = useState('1');
  const [contactMsg, setContactMsg] = useState('');
  const [co, setCo] = useState<CheckoutValues>({ deliveryMethod: 'delivery', address: user?.address || '', phone: user?.phone || '', payment: 'cod' });
  const [purchasing, setPurchasing] = useState(false);
  const [feedback, setFeedback] = useState<{ type: 'success' | 'error'; text: string } | null>(null);

  // Sell Produce Modal (for Farmers)
  const [showSellModal, setShowSellModal] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<CachedProduceListing | null>(null);
  const [removing, setRemoving] = useState(false);
  const [rowMsg, setRowMsg] = useState('');
  const [cropName, setCropName] = useState('');
  const [sellCat, setSellCat] = useState('Grains & Cereals');
  const [quantity, setQuantity] = useState('');
  const [unit, setUnit] = useState('kg');
  const [pricePerUnit, setPricePerUnit] = useState('');
  const [location, setLocation] = useState(user?.region || 'Central Luzon');
  const [desc, setDesc] = useState('');
  const [sellImageFile, setSellImageFile] = useState<File | null>(null);
  const [sellImagePreview, setSellImagePreview] = useState<string>('');
  const sellFileInputRef = useRef<HTMLInputElement>(null);
  const [submittingSell, setSubmittingSell] = useState(false);
  const [sellErr, setSellErr] = useState('');

  const fetchListings = async () => {
    setLoading(true);
    try {
      if (navigator.onLine) {
        const data = await api.listProduce(search, selectedCategory, { location: place, minPrice, maxPrice });
        setListings(data);
        // Cache to IndexedDB for offline read
        if (!search && selectedCategory === 'All' && !filtered) { // a filtered answer must not replace the saved full list
          await db.produceCache.clear();
          await db.produceCache.bulkPut(data.map(slimListing));
        }
      } else {
        let cached = await db.produceCache.toArray();
        if (selectedCategory !== 'All') {
          cached = cached.filter((c) => c.category === selectedCategory);
        }
        if (search) {
          cached = cached.filter((c) => c.cropName.toLowerCase().includes(search.toLowerCase()));
        }
        setListings(cached);
      }
    } catch (e) {
      console.warn('Network request failed, reading produce listings from IndexedDB cache:', e);
      let cached = await db.produceCache.toArray();
      if (selectedCategory !== 'All') {
        cached = cached.filter((c) => c.category === selectedCategory);
      }
      if (search) {
        cached = cached.filter((c) => c.cropName.toLowerCase().includes(search.toLowerCase()));
      }
      setListings(cached);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchListings();
  }, [search, selectedCategory, place, minPrice, maxPrice]);

  // /market/:id opens that listing (a shared link); closing it goes back to the list.
  useEffect(() => {
    if (!routeId) return;
    api.getProduceListing(routeId).then(setSelectedItem).catch(() => navigate('/marketplace', { replace: true }));
  }, [routeId]);

  // The seller's name, place and accepted methods, shown before any order (no numbers).
  useEffect(() => {
    setSeller(null);
    if (selectedItem?.farmerId && isOnline) api.getSellerPublic(selectedItem.farmerId).then(setSeller).catch(() => undefined);
  }, [selectedItem?.id]);

  const closeItem = () => { setSelectedItem(null); if (routeId) navigate('/marketplace', { replace: true }); };

  const startEdit = (item: CachedProduceListing) => {
    setEditingId(item.id); setCropName(item.cropName); setSellCat(item.category); setQuantity(String(item.quantity)); setUnit(item.unit);
    setPricePerUnit(String(item.pricePerUnit)); setLocation(item.location); setDesc(item.description || ''); setSellImageFile(null);
    setSellImagePreview(item.photos?.[0] ? getImageUrl(item.photos[0]) : ''); setSellErr(''); setShowSellModal(true);
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    setRemoving(true);
    try { await api.deleteProduceListing(deleting.id); setDeleting(null); setRowMsg('Listing deleted.'); fetchListings(); }
    catch (err: any) { setRowMsg(err.response?.data?.error || 'Could not delete the listing.'); setDeleting(null); }
    finally { setRemoving(false); }
  };

  const handleBuy = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedItem) return;
    const qty = Number(purchaseQty);
    if (!qty || qty <= 0) {
      setFeedback({ type: 'error', text: 'Please enter a valid quantity.' });
      return;
    }
    if (qty > selectedItem.quantity) {
      setFeedback({ type: 'error', text: `Only ${selectedItem.quantity} ${selectedItem.unit} available.` });
      return;
    }
    const problem = checkoutProblem(co);
    if (problem) { setFeedback({ type: 'error', text: problem }); return; }
    setPurchasing(true);
    setFeedback(null);
    try {
      await api.initiatePurchase({
        listingId: selectedItem.id,
        quantity: qty,
        contactMessage: orderMessage(co, contactMsg),
        deliveryMethod: co.deliveryMethod,
        deliveryAddress: co.deliveryMethod === 'delivery' ? co.address : undefined,
        paymentMethod: co.payment,
      });
      setFeedback({ type: 'success', text: 'Purchase request sent! Track under your order history.' });
      setTimeout(() => {
        closeItem();
        setFeedback(null);
      }, 1500);
    } catch (err: any) {
      setFeedback({ type: 'error', text: err.response?.data?.error || 'Purchase failed.' });
    } finally {
      setPurchasing(false);
    }
  };

  const handleCreateListing = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!cropName || !quantity || !pricePerUnit) {
      setSellErr('Please fill in crop name, quantity, and price.');
      return;
    }
    setSubmittingSell(true);
    setSellErr('');

    if (editingId) { // editing is online only: a queued edit could overwrite a sale made in the meantime
      try {
        let photos: string[] | undefined;
        if (sellImageFile) photos = [(await api.uploadImage(sellImageFile)).url];
        await api.updateProduceListing(editingId, { cropName, category: sellCat, quantity: Number(quantity), unit, pricePerUnit: Number(pricePerUnit), location, description: desc, ...(photos ? { photos } : {}) });
        setShowSellModal(false); setEditingId(null); setSellImageFile(null); setSellImagePreview('');
        fetchListings();
      } catch (err: any) {
        setSellErr(err.response?.data?.error || 'Could not save your changes. Try again.');
      } finally { setSubmittingSell(false); }
      return;
    }

    let uploadedPhotoUrl = '';
    let forceQueue = false; // the photo could not be sent for lack of an answer: queue the listing, the sync uploads the photo
    if (sellImageFile && isOnline) {
      try {
        const uploadRes = await api.uploadImage(sellImageFile);
        uploadedPhotoUrl = uploadRes.url;
      } catch (uploadErr) {
        if (!isNoAnswer(uploadErr) && (uploadErr as any)?.response?.status < 500) {
          setSellErr((uploadErr as any).response?.data?.error || 'The photo was not accepted. Choose another one.');
          setSubmittingSell(false);
          return;
        }
        forceQueue = true;
      }
    }

    const payload = {
      cropName,
      category: sellCat,
      quantity: Number(quantity),
      unit,
      pricePerUnit: Number(pricePerUnit),
      location,
      description: desc,
      photos: uploadedPhotoUrl ? [uploadedPhotoUrl] : (sellImagePreview ? [sellImagePreview] : []),
    };

    try {
      if (isOnline && !forceQueue) {
        await api.createProduceListing({ ...payload, photos: payload.photos.filter((ph) => !/^(data|blob):/i.test(ph)) }); // a local preview is never sent
        fetchListings();
      } else {
        const tempId = `offline-${Date.now()}`;
        const localRecord: CachedProduceListing = {
          ...payload,
          id: tempId,
          farmerName: `${user?.firstName || 'Local'} ${user?.lastName || 'Farmer'}`,
          createdAt: new Date().toISOString(),
          pendingSync: true,
        };
        await db.produceCache.put(localRecord);
        await enqueueOfflineItem('PRODUCE_LISTING', { ...payload, tempId });
        setListings((prev) => [localRecord, ...prev]);
      }

      setShowSellModal(false);
      setCropName(''); setQuantity(''); setPricePerUnit(''); setDesc('');
      setSellImageFile(null); setSellImagePreview('');
      if (sellFileInputRef.current) sellFileInputRef.current.value = '';
    } catch (err: any) {
      if (!isNoAnswer(err)) { setSellErr(err.response?.data?.error || 'The server did not accept this listing. Check it and try again.'); return; } // a refusal is never queued: the form stays open
      console.warn('Listing creation failed, queuing offline:', err);
      const tempId = `offline-${Date.now()}`;
      const localRecord: CachedProduceListing = {
        ...payload,
        id: tempId,
        farmerName: `${user?.firstName || 'Local'} ${user?.lastName || 'Farmer'}`,
        createdAt: new Date().toISOString(),
        pendingSync: true,
      };
      await db.produceCache.put(localRecord);
      await enqueueOfflineItem('PRODUCE_LISTING', { ...payload, tempId });
      setListings((prev) => [localRecord, ...prev]);

      setShowSellModal(false);
      setCropName(''); setQuantity(''); setPricePerUnit(''); setDesc('');
      setSellImageFile(null); setSellImagePreview('');
      if (sellFileInputRef.current) sellFileInputRef.current.value = '';
    } finally {
      setSubmittingSell(false);
    }
  };

  return (
    <div>
      {/* ── Top Bar ──────────────────────────────────────────── */}
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}>
          <span aria-hidden="true">←</span> Back
        </button>
        <div className="top-bar-title">Produce Marketplace</div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
          <button
            className="btn-action"
            style={{ fontSize: 12, padding: '6px 10px' }}
            onClick={() => navigate('/produce/orders')}
          >
            <Icon name="package" /> Orders
          </button>
          {isPurchaser(user?.role) && <button className="btn-action" style={{ fontSize: 12, padding: '6px 10px' }} onClick={() => navigate('/produce/cart')}><Icon name="cart" /> Cart</button>}
          {user?.role === 'farmer' && (
            <button className="btn-action" onClick={() => { setEditingId(null); setShowSellModal(true); }}>
              + Sell
            </button>
          )}
        </div>
      </div>

      {/* ── Search Bar ────────────────────────────────────────── */}
      <div className="search-bar-wrap">
        <input
          className="search-input"
          placeholder="Search crop name (e.g. Rice, Mango)..."
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>

      <div className="search-bar-wrap" style={{ paddingTop: 0 }}>
        <button className="btn-action" type="button" aria-expanded={showFilters} onClick={() => setShowFilters((v) => !v)}>
          <Icon name="filter" /> Filters{filtered ? ' (on)' : ''}
        </button>
        {filtered && <button className="btn-action" type="button" style={{ marginLeft: 6 }} onClick={() => { setPlace(''); setMinPrice(''); setMaxPrice(''); }}>Clear</button>}
        {showFilters && (
          <div style={{ marginTop: 8 }}>
            <label className="label" htmlFor="f-place">Place (town or province)</label>
            <input id="f-place" className="input" value={place} onChange={(e) => setPlace(e.target.value)} />
            <div className="field-row">
              <div className="field"><label className="label" htmlFor="f-min">Lowest price (₱)</label><input id="f-min" className="input" type="number" min="0" inputMode="decimal" value={minPrice} onChange={(e) => setMinPrice(e.target.value)} /></div>
              <div className="field"><label className="label" htmlFor="f-max">Highest price (₱)</label><input id="f-max" className="input" type="number" min="0" inputMode="decimal" value={maxPrice} onChange={(e) => setMaxPrice(e.target.value)} /></div>
            </div>
          </div>
        )}
      </div>

      {filtered && (
        <div className="chips-scroll" style={{ padding: '0 16px 8px' }} aria-label="Active filters">
          {place && <button className="chip active" type="button" aria-label={`Remove place filter ${place}`} onClick={() => setPlace('')}>{place} <Icon name="close" /></button>}
          {minPrice && <button className="chip active" type="button" aria-label={`Remove lowest price filter ${minPrice}`} onClick={() => setMinPrice('')}>From ₱{minPrice} <Icon name="close" /></button>}
          {maxPrice && <button className="chip active" type="button" aria-label={`Remove highest price filter ${maxPrice}`} onClick={() => setMaxPrice('')}>Up to ₱{maxPrice} <Icon name="close" /></button>}
        </div>
      )}

      {/* ── Category Chips ────────────────────────────────────── */}
      <div className="chips-wrapper">
        <div className="chips-scroll">
          {categories.map((cat) => (
            <button
              key={cat}
              className={`chip ${selectedCategory === cat ? 'active' : ''}`}
              onClick={() => setSelectedCategory(cat)}
            >
              {cat}
            </button>
          ))}
        </div>
      </div>

      {/* ── Listings ──────────────────────────────────────────── */}
      <div role="status" aria-live="polite">{rowMsg && <div className="success-box" style={{ margin: '8px 16px' }}>{rowMsg}</div>}</div>
      <div className="scroll-content">
        <div className="sr-only" role="status" aria-live="polite">{loading ? '' : `${listings.length} listings`}</div>
        {loading ? (
          <Spinner />
        ) : listings.length === 0 ? (
          <div className="empty-card">
            <div className="empty-icon"><Icon name="crop" /></div>
            <div className="empty-title">No produce listings found</div>
            <div className="empty-desc">Try searching for a different crop or category.</div>
          </div>
        ) : (
          listings.map((item) => {
            const isOwnListing = Boolean(
              user && (
                (item as any).farmerId === user.id ||
                item.farmerName?.toLowerCase() === `${user.firstName} ${user.lastName}`.toLowerCase()
              )
            );
            return (
              <div key={item.id} className="listing-card">
                <div className="listing-card-header">
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                    <span className="category-badge">{item.category}</span>
                    {item.pendingSync && <span className="pending-badge">Pending Sync <Icon name="pending" /></span>}
                    {isOwnListing && (
                      <span className="badge" style={{ backgroundColor: '#e2e8f0', color: '#475569', fontSize: 11 }}>
                        Your Crop
                      </span>
                    )}
                  </div>
                  <span className="empty-desc"><Icon name="location" /> {item.location}</span>
                </div>

                {item.photos && item.photos.length > 0 && (
                  <img
                    src={getImageUrl(item.photos[0])}
                    alt={item.cropName}
                    style={{ width: '100%', height: '140px', objectFit: 'cover', borderRadius: '10px', marginTop: 8 }}
                  />
                )}

                <div className="quick-title" style={{ marginTop: 4 }}>{item.cropName}</div>
                <div className="empty-desc" style={{ marginBottom: 8 }}>by {item.farmerName}</div>

                <div className="price-row">
                  <span className="price-value">₱{item.pricePerUnit.toLocaleString()}</span>
                  <span className="price-unit"> / {item.unit}</span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, color: '#64748b', marginBottom: 12 }}>
                  <span>Available: <strong>{item.quantity} {item.unit}</strong></span>
                  <span>Batch Val: <strong>₱{(item.quantity * item.pricePerUnit).toLocaleString()}</strong></span>
                </div>

                {isOwnListing ? (
                  <>
                  <div style={{
                    padding: '8px 12px',
                    backgroundColor: '#f8fafc',
                    border: '1px solid #e2e8f0',
                    borderRadius: 8,
                    fontSize: 12,
                    fontWeight: 700,
                    color: '#64748b',
                    textAlign: 'center',
                  }}>
                    <Icon name="seedling" /> Your Listing
                  </div>
                  {!item.pendingSync && (
                    <div style={{ display: 'flex', gap: 8, marginTop: 8 }}>
                      <button type="button" className="btn btn-secondary" disabled={!isOnline} onClick={() => startEdit(item)}>Edit {item.cropName}</button>
                      <button type="button" className="btn btn-secondary" disabled={!isOnline} onClick={() => setDeleting(item)}>Delete {item.cropName}</button>
                    </div>
                  )}
                  </>
                ) : (
                  <button
                    className="btn btn-primary"
                    style={{ fontSize: 13, padding: 10 }}
                    onClick={() => {
                      if (isOnline) { navigate(`/market/${item.id}`); return; }
                      setSelectedItem(item);
                      setPurchaseQty('1');
                      setContactMsg('');
                      setFeedback(null);
                    }}
                  >
                    View Details & Order
                  </button>
                )}
              </div>
            );
          })
        )}
      </div>

      {deleting && (
        <Sheet title="Delete this listing?" onClose={() => setDeleting(null)}>
          <div style={{ padding: '0 16px 16px' }}>
            <p>{deleting.cropName} will be removed from the marketplace. Orders already placed are not changed.</p>
            <button className="btn btn-primary" type="button" disabled={removing} onClick={confirmDelete}>{removing ? <Spinner size={20} /> : 'Delete listing'}</button>
            <button className="btn btn-secondary" type="button" onClick={() => setDeleting(null)}>Keep it</button>
          </div>
        </Sheet>
      )}

      {/* ── Farmer: Sell Produce Modal ─────────────────────────── */}
      {showSellModal && (
        <div className="modal-backdrop" onClick={() => { setShowSellModal(false); setEditingId(null); }}>
          <div className="modal-sheet" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div className="modal-title">{editingId ? 'Edit your listing' : 'List Produce for Sale'}</div>
              <button className="modal-close" aria-label="Close" onClick={() => { setShowSellModal(false); setEditingId(null); }}><Icon name="close" /></button>
            </div>

            <form onSubmit={handleCreateListing}>
              {sellErr && <div className="error-box">{sellErr}</div>}

              <div className="field">
                <label className="label" htmlFor="sell-crop">Crop Name *</label>
                <input
                  id="sell-crop"
                  className="input"
                  placeholder="e.g. Yellow Corn, Dinorado Rice"
                  value={cropName}
                  onChange={(e) => setCropName(e.target.value)}
                  required
                />
              </div>

              <div className="field">
                <label className="label" htmlFor="sell-cat">Category</label>
                <select
                  id="sell-cat"
                  className="input"
                  value={sellCat}
                  onChange={(e) => setSellCat(e.target.value)}
                >
                  {categories.filter((c) => c !== 'All').map((c) => (
                    <option key={c} value={c}>{c}</option>
                  ))}
                </select>
              </div>

              <div className="field-row">
                <div className="field">
                  <label className="label" htmlFor="sell-qty">Quantity *</label>
                  <input
                    id="sell-qty"
                  className="input"
                    type="number"
                    placeholder="100"
                    value={quantity}
                    onChange={(e) => setQuantity(e.target.value)}
                    required
                  />
                </div>
                <div className="field">
                  <label className="label" htmlFor="sell-unit">Unit</label>
                  <input
                    id="sell-unit"
                  className="input"
                    placeholder="kg / sack"
                    value={unit}
                    onChange={(e) => setUnit(e.target.value)}
                  />
                </div>
              </div>

              <div className="field">
                <label className="label" htmlFor="sell-price">Price per Unit (₱) *</label>
                <input
                  id="sell-price"
                  className="input"
                  type="number"
                  step="0.01"
                  placeholder="25.00"
                  value={pricePerUnit}
                  onChange={(e) => setPricePerUnit(e.target.value)}
                  required
                />
              </div>

              <div className="field">
                <label className="label" htmlFor="sell-loc">Farm Location</label>
                <input
                  id="sell-loc"
                  className="input"
                  placeholder="e.g. Cabanatuan, Nueva Ecija"
                  value={location}
                  onChange={(e) => setLocation(e.target.value)}
                />
              </div>

              <div className="field">
                <label className="label" htmlFor="sell-photo">Produce Photo (optional)</label>
                <input
                  ref={sellFileInputRef}
                  id="sell-photo"
                  type="file"
                  accept="image/*"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) {
                      setSellImageFile(file);
                      setSellImagePreview(URL.createObjectURL(file));
                    }
                  }}
                  style={{ display: 'none' }}
                />

                {!sellImagePreview ? (
                  <button
                    type="button"
                    className="btn btn-secondary"
                    style={{ width: '100%', padding: '12px', borderStyle: 'dashed', borderColor: 'var(--color-primary, #15803d)', color: 'var(--color-primary, #15803d)' }}
                    onClick={() => sellFileInputRef.current?.click()}
                  >
                    <Icon name="camera" /> Attach Crop Photo
                  </button>
                ) : (
                  <div style={{ display: 'flex', alignItems: 'center', gap: 12, padding: 8, borderRadius: 8, backgroundColor: '#f0fdf4', border: '1px solid #bbf7d0' }}>
                    <img
                      src={sellImagePreview}
                      alt="Crop preview"
                      style={{ width: 48, height: 48, borderRadius: 6, objectFit: 'cover' }}
                    />
                    <span style={{ fontSize: 13, flex: 1, fontWeight: 600, color: '#166534' }}>
                      {sellImageFile?.name || 'Photo selected'}
                    </span>
                    <button
                      type="button"
                      onClick={() => {
                        setSellImageFile(null);
                        setSellImagePreview('');
                        if (sellFileInputRef.current) sellFileInputRef.current.value = '';
                      }}
                      style={{ border: 'none', background: 'none', color: '#ef4444', fontWeight: 700, padding: '4px 8px', cursor: 'pointer' }}
                    >
                      <Icon name="close" />
                    </button>
                  </div>
                )}
              </div>

              <div className="field">
                <label className="label" htmlFor="sell-desc">Description (optional)</label>
                <textarea
                  id="sell-desc"
                  className="input input-textarea"
                  placeholder="Harvest date, quality grade, organic..."
                  value={desc}
                  onChange={(e) => setDesc(e.target.value)}
                  rows={2}
                />
              </div>

              <button className="btn btn-primary" type="submit" disabled={submittingSell}>
                {submittingSell ? <Spinner size={20} /> : editingId ? 'Save changes' : !isOnline ? <>Publish Produce Offline <Icon name="bolt" /></> : 'Publish Produce Listing'}
              </button>
            </form>
          </div>
        </div>
      )}

      {/* ── Buyer: Purchase Request Modal ───────────────────────── */}
      {selectedItem && (
        <div className="modal-backdrop" onClick={closeItem}>
          <div className="modal-sheet" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <div className="modal-title">Order Request</div>
              <button className="modal-close" aria-label="Close" onClick={closeItem}><Icon name="close" /></button>
            </div>

            <div className="section-title" style={{ color: 'var(--color-accent)' }}>{selectedItem.cropName}</div>
            <Gallery photos={selectedItem.photos} label={selectedItem.cropName} />
            <div className="empty-desc">Farmer: <Link to={`/seller/${selectedItem.farmerId}`}>{selectedItem.farmerName}</Link>{seller?.municipality ? `, ${seller.municipality}` : ''}</div>
            {seller && (seller.hasGcash || seller.hasMaya || seller.hasBank) && (
              <div className="empty-desc">Accepts: {[seller.hasGcash && 'GCash', seller.hasMaya && 'Maya', seller.hasBank && 'Bank transfer'].filter(Boolean).join(', ')}</div>
            )}
            <div className="empty-desc" style={{ marginBottom: 12 }}>
              Price: ₱{selectedItem.pricePerUnit} / {selectedItem.unit}
            </div>

            {feedback && (
              <div className={feedback.type === 'error' ? 'error-box' : 'success-box'}>
                {feedback.text}
              </div>
            )}

            {user && (selectedItem.farmerName?.toLowerCase() === `${user.firstName} ${user.lastName}`.toLowerCase() || (selectedItem as any).farmerId === user.id) ? (
              <div className="rbac-box" style={{ backgroundColor: '#fff1f2', color: '#9f1239' }}>
                You cannot order your own produce listing.
              </div>
            ) : isPurchaser(user?.role) ? (
              <form onSubmit={handleBuy}>
                <div className="field">
                  <label className="label" htmlFor="order-qty">Quantity Needed ({selectedItem.unit})</label>
                  <input
                    id="order-qty"
                    className="input"
                    type="number"
                    value={purchaseQty}
                    onChange={(e) => setPurchaseQty(e.target.value)}
                    required
                  />
                </div>

                <CheckoutFields value={co} onChange={setCo} />
                <div className="field">
                  <label className="label" htmlFor="order-note">Note to the farmer (optional)</label>
                  <textarea
                    id="order-note"
                    className="input input-textarea"
                    placeholder="Anything the farmer should know..."
                    value={contactMsg}
                    onChange={(e) => setContactMsg(e.target.value)}
                    rows={2}
                  />
                </div>

                <div className="total-row">
                  <span className="total-label">Total Estimate:</span>
                  <span className="total-value">
                    ₱{((Number(purchaseQty) || 0) * selectedItem.pricePerUnit).toLocaleString()}
                  </span>
                </div>

                <button className="btn btn-primary" type="submit" disabled={purchasing || !isOnline}>
                  {purchasing ? <Spinner size={20} /> : !isOnline ? 'Requires Internet' : 'Submit Order Request'}
                </button>
                {selectedItem.farmerId && <MessageButton recipientId={selectedItem.farmerId} label="Message the farmer" context={{ type: 'produce', referenceId: selectedItem.id, title: selectedItem.cropName, price: selectedItem.pricePerUnit, unit: selectedItem.unit, image: selectedItem.photos?.[0] }} />}
                <button
                  className="btn btn-secondary"
                  type="button"
                  onClick={() => {
                    const qty = Math.max(1, Number(purchaseQty) || 1);
                    addToProduceCart({ id: selectedItem.id, cropName: selectedItem.cropName, farmerId: selectedItem.farmerId, farmerName: selectedItem.farmerName, unit: selectedItem.unit, pricePerUnit: selectedItem.pricePerUnit, quantity: qty, maxQuantity: selectedItem.quantity });
                    closeItem();
                    navigate('/produce/cart');
                  }}
                >
                  Add to crop cart
                </button>
              </form>
            ) : (
              <div className="rbac-box">
                Only registered <strong>Buyers</strong> and <strong>Farmers</strong> can place crop order requests.
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
