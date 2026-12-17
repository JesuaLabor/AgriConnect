import React, { useState, useEffect, useRef } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { supplyApi } from '../api/supply';
import { api, getImageUrl } from '../api';
import { useToast } from '../contexts/ToastContext';
import { ConfirmDeleteModal } from '../components/ConfirmDeleteModal';
import { ManageHeader, ManageStats, ManageToolbar, ManageSort, ManageList, ManageCard, ManageDeleteButton, ManageEmpty } from '../components/manage/ManageList';
import { ManageItemSkeleton } from '../components/PageSkeletons';
import type { SupplyCategory, SupplyProduct } from '../types/supply';
import { SUPPLY_CATEGORIES } from '../types/supply';
import { Icon } from '../components/Icon';

import { CloseButton } from '../components/CloseButton';
export const ManageSupplyProductsPage: React.FC = () => {
  const navigate = useNavigate();
  const { user } = useAuth();
  const [products, setProducts] = useState<SupplyProduct[]>([]);
  const [loading, setLoading] = useState(true);

  // Form
  const [showForm, setShowForm] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);

  // Filters & Sorting
  const [searchQuery, setSearchQuery] = useState('');
  const [filterCategory, setFilterCategory] = useState<string>('all');
  const [sortBy, setSortBy] = useState<'newest' | 'price_asc' | 'price_desc' | 'stock_desc' | 'stock_asc'>('newest');

  const [name, setName] = useState('');
  const [category, setCategory] = useState<SupplyCategory>('fertilizer');
  const [description, setDescription] = useState('');
  const [price, setPrice] = useState<number | ''>('');
  const [stockQuantity, setStockQuantity] = useState<number | ''>('');
  const [unit, setUnit] = useState('sack (50kg)');
  const [location, setLocation] = useState('');
  const [imageFile, setImageFile] = useState<File | null>(null);
  const [imagePreview, setImagePreview] = useState<string>('');
  const [existingImageUrl, setExistingImageUrl] = useState<string>('');
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [saving, setSaving] = useState(false);
  const { success: toastSuccess, error: toastError } = useToast();

  const currentCatConfig = SUPPLY_CATEGORIES.find((c) => c.key === category);

  const handleCategoryChange = (newCat: SupplyCategory) => {
    setCategory(newCat);
    const conf = SUPPLY_CATEGORIES.find((c) => c.key === newCat);
    if (conf && conf.suggestedUnits.length > 0 && !editingId) {
      setUnit(conf.suggestedUnits[0]);
    }
  };

  const fetchMyProducts = async () => {
    if (!user) return;
    setLoading(true);
    try {
      const data = await supplyApi.listMyProducts();
      setProducts(data);
    } catch (err) {
      console.error('Failed to load products:', err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchMyProducts();
  // eslint-disable-next-line react-hooks/exhaustive-deps -- reviewed: intentionally limited to the listed inputs (adding the missing one would re-run it needlessly or in a loop)
  }, [user]);

  const handleOpenForm = (product?: SupplyProduct) => {
    setImageFile(null);
    if (fileInputRef.current) fileInputRef.current.value = '';
    if (product) {
      setEditingId(product.id);
      setName(product.name);
      setCategory(product.category);
      setDescription(product.description);
      setPrice(product.price);
      setStockQuantity(product.stockQuantity);
      setUnit(product.unit);
      setLocation(product.location || '');
      const img = product.images?.[0] || '';
      setExistingImageUrl(img);
      setImagePreview(img ? getImageUrl(img) : '');
    } else {
      setEditingId(null);
      setName('');
      setCategory('fertilizer');
      setDescription('');
      setPrice('');
      setStockQuantity('');
      setUnit('sack (50kg)');
      setLocation(
        user?.municipality && user?.province
          ? `${user.municipality}, ${user.province}`
          : user?.address || 'Northern Mindanao'
      );
      setExistingImageUrl('');
      setImagePreview('');
    }
    setShowForm(true);
  };

  const handleImageChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (file) {
      setImageFile(file);
      setImagePreview(URL.createObjectURL(file));
    }
  };

  const handleRemoveImage = () => {
    setImageFile(null);
    setExistingImageUrl('');
    setImagePreview('');
    if (fileInputRef.current) fileInputRef.current.value = '';
  };

  const handleSaveProduct = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);

    let finalImageUrl = existingImageUrl;
    if (imageFile) {
      try {
        const uploadRes = await api.uploadImage(imageFile);
        finalImageUrl = uploadRes.url;
      } catch (err: any) {
        toastError('Upload Failed', 'Failed to upload product image: ' + (err.response?.data?.error || err.message));
        setSaving(false);
        return;
      }
    }

    const parsedPrice = typeof price === 'number' ? price : parseFloat(String(price));
    const parsedStock = typeof stockQuantity === 'number' ? stockQuantity : parseInt(String(stockQuantity), 10);

    if (isNaN(parsedPrice) || parsedPrice <= 0) {
      toastError('Invalid Price', 'Please enter a valid product price greater than ₱0.');
      setSaving(false);
      return;
    }

    if (isNaN(parsedStock) || parsedStock < 0) {
      toastError('Invalid Stock', 'Please enter a valid stock quantity (0 or greater).');
      setSaving(false);
      return;
    }

    const payload = {
      name,
      category,
      description,
      price: parsedPrice,
      stockQuantity: parsedStock,
      unit,
      location,
      images: finalImageUrl ? [finalImageUrl] : [],
    };

    try {
      if (editingId) {
        await supplyApi.updateProduct(editingId, payload);
        toastSuccess('Product Updated', `"${name}" has been updated successfully!`);
      } else {
        await supplyApi.createProduct(payload);
        toastSuccess('Product Added', `"${name}" has been added to your inventory!`);
      }
      setShowForm(false);
      setImageFile(null);
      setExistingImageUrl('');
      setImagePreview('');
      fetchMyProducts();
    } catch (err: any) {
      toastError('Save Failed', err.response?.data?.error || 'Failed to save product.');
    } finally {
      setSaving(false);
    }
  };

  const togglePause = async (item: SupplyProduct) => {
    const pausing = !item.paused;
    try {
      await supplyApi.updateProduct(item.id, { paused: pausing });
      toastSuccess(pausing ? 'Product Paused' : 'Product Resumed', pausing ? `"${item.name}" is hidden from the store until you resume it.` : `"${item.name}" is back in the store.`);
      fetchMyProducts();
    } catch (err: any) {
      toastError('Update Failed', err.response?.data?.error || 'Could not update the product.');
    }
  };

  const [productToDelete, setProductToDelete] = useState<SupplyProduct | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);

  const handleConfirmDelete = async () => {
    if (!productToDelete) return;
    setIsDeleting(true);
    try {
      await supplyApi.deleteProduct(productToDelete.id);
      toastSuccess('Product Deleted', `"${productToDelete.name}" has been permanently removed.`);
      setProductToDelete(null);
      fetchMyProducts();
    } catch (err: any) {
      toastError('Delete Failed', err.response?.data?.error || 'Failed to delete product');
    } finally {
      setIsDeleting(false);
    }
  };

  // KPI Metrics
  const inStore = products.filter((p) => !p.paused);
  const pausedCount = products.length - inStore.length;
  const totalProducts = inStore.length;
  const totalInventoryValue = inStore.reduce((sum, p) => sum + p.price * p.stockQuantity, 0);
  const activeCategoriesCount = new Set(inStore.map((p) => p.category)).size;
  const lowStockCount = inStore.filter((p) => p.stockQuantity > 0 && p.stockQuantity <= 10).length;
  const outOfStockCount = inStore.filter((p) => p.stockQuantity === 0).length;
  const lowStockProducts = lowStockCount + outOfStockCount;

  // Filter & Sort
  const sortedAndFilteredProducts = products
    .filter((item) => {
      const matchesCat = filterCategory === 'all' || item.category === filterCategory;
      const matchesSearch =
        !searchQuery.trim() ||
        item.name.toLowerCase().includes(searchQuery.toLowerCase()) ||
        item.description?.toLowerCase().includes(searchQuery.toLowerCase()) ||
        item.location?.toLowerCase().includes(searchQuery.toLowerCase());
      return matchesCat && matchesSearch;
    })
    .sort((a, b) => {
      if (sortBy === 'price_asc') return a.price - b.price;
      if (sortBy === 'price_desc') return b.price - a.price;
      if (sortBy === 'stock_desc') return b.stockQuantity - a.stockQuantity;
      if (sortBy === 'stock_asc') return a.stockQuantity - b.stockQuantity;
      return new Date(b.createdAt || 0).getTime() - new Date(a.createdAt || 0).getTime();
    });

  // "15 pieces", "1 piece"; abbreviations and units with a size such as "sack (50kg)" stay as they are
  const plural = (n: number, unit: string) => (n === 1 || !/^[a-z]+$/i.test(unit) || /^(kg|g|mg|ml|l|lb|lbs|oz|pc|pcs|m|cm|mm)$/i.test(unit) ? unit : `${unit}s`);

  return (
    <div className="app-container" style={{ paddingBottom: '40px' }}>
      <ManageHeader
        eyebrow={<><Icon name="store" /> Agri-Supply Partner Hub</>}
        title="My Products"
        subtitle="Add, update, and manage supplies, feeds, veterinary medicine, and tools listed for local farmers."
        secondary={{ icon: <Icon name="package" />, label: 'View Orders Received', compactLabel: 'Orders', onClick: () => navigate('/supply/orders') }}
        primary={{ label: '+ Add New Product', compactLabel: '+ Add', onClick: () => handleOpenForm() }}
      />

      <ManageStats
        label="Store summary"
        items={[
          { label: 'Listed Products', icon: <Icon name="package" />, value: totalProducts, hint: pausedCount > 0 ? `Active in Store (${pausedCount} paused)` : 'Active in Store' },
          { label: 'Total Stock Value', icon: <Icon name="money" />, value: `₱${totalInventoryValue.toLocaleString('en-US', { maximumFractionDigits: 0 })}`, hint: 'Estimated retail value' },
          { label: 'Categories Offered', icon: <Icon name="tag" />, value: activeCategoriesCount, hint: `Across ${SUPPLY_CATEGORIES.length} available` },
          {
            label: 'Low Stock Alert',
            icon: <Icon name="warning" />,
            value: lowStockProducts,
            hint: lowStockProducts > 0 ? [lowStockCount > 0 && `${lowStockCount} low (≤ 10)`, outOfStockCount > 0 && `${outOfStockCount} out of stock`].filter(Boolean).join(', ') : 'All items well stocked',
            warn: lowStockProducts > 0,
          },
        ]}
      />

      <ManageToolbar
        query={searchQuery}
        onQuery={setSearchQuery}
        placeholder="Search by name, brand or location"
        searchLabel="Search your products"
        countText={`Showing ${sortedAndFilteredProducts.length} of ${products.length} product${products.length !== 1 ? 's' : ''}`}
        extra={
          <ManageSort
            value={sortBy}
            onChange={(v) => setSortBy(v as typeof sortBy)}
            options={[
              { value: 'newest', label: 'Recently Added' },
              { value: 'price_asc', label: 'Price: Low to High' },
              { value: 'price_desc', label: 'Price: High to Low' },
              { value: 'stock_desc', label: 'Highest Stock' },
              { value: 'stock_asc', label: 'Lowest Stock' },
            ]}
          />
        }
        chipsLabel="Filter products by category"
        active={filterCategory}
        onPick={setFilterCategory}
        chips={[
          { key: 'all', icon: <Icon name="store" />, label: 'All', count: products.length },
          ...SUPPLY_CATEGORIES.map((cat) => ({
            key: cat.key,
            icon: <span aria-hidden="true">{cat.icon}</span>,
            label: cat.label,
            count: products.filter((p) => p.category === cat.key).length,
          })),
        ]}
      />

      {/* Product List */}
      {loading ? (
        <div className="manage-list" role="status" aria-label="Loading your store inventory...">
          <ManageItemSkeleton />
          <ManageItemSkeleton />
          <ManageItemSkeleton />
        </div>
      ) : products.length === 0 ? (
        <ManageEmpty
          dashed
          icon={<><Icon name="store" /><Icon name="crop" /></>}
          title="No supply products listed yet"
          text="Start listing animal feeds, veterinary biologics, fertilizers, crop protection, seeds, or machinery for farmers."
          action={{ label: '+ Add Your First Product', onClick: () => handleOpenForm(), primary: true }}
        />
      ) : sortedAndFilteredProducts.length === 0 ? (
        <ManageEmpty
          icon={<Icon name="search" />}
          title="No matching products"
          text="Try clearing your search query or choosing another category."
          action={{ label: 'Reset Filters', onClick: () => { setSearchQuery(''); setFilterCategory('all'); } }}
        />
      ) : (
        <ManageList>
          {sortedAndFilteredProducts.map((item) => {
            const catConf = SUPPLY_CATEGORIES.find((c) => c.key === item.category);
            const isLowStock = item.stockQuantity > 0 && item.stockQuantity <= 10;
            const isOutOfStock = item.stockQuantity === 0;
            const isPaused = !!item.paused;

            return (
              <ManageCard
                key={item.id}
                image={item.images && item.images.length > 0 ? getImageUrl(item.images[0]) : undefined}
                imageAlt={item.name}
                fallbackIcon={catConf?.icon}
                title={item.name}
                badge={{ icon: catConf?.icon, label: catConf?.label || item.category.replace(/_/g, ' ') }}
                price={`₱${item.price.toLocaleString()} per ${item.unit}`}
                meta={
                  <>
                    <span>{item.stockQuantity} {plural(item.stockQuantity, item.unit)} available</span>
                    {item.location && <span><Icon name="location" /> {item.location}</span>}
                  </>
                }
                description={item.description}
                status={{
                  tone: isPaused ? 'warning' : isOutOfStock ? 'danger' : isLowStock ? 'warning' : 'verified',
                  label: isPaused ? <><Icon name="pause" /> Temporarily Paused{isOutOfStock ? ' · Out of stock' : isLowStock ? ' · Low stock' : ''}</> : isOutOfStock ? <><Icon name="package" /> Out of Stock</> : isLowStock ? <><Icon name="warning" /> Low Stock</> : '✓ In Stock',
                }}
                actions={
                  <>
                    <button type="button" onClick={() => togglePause(item)} className="btn btn-secondary manage-btn-action">
                      {isPaused ? 'Resume Sale' : 'Pause Sale'}
                    </button>
                    <button type="button" onClick={() => handleOpenForm(item)} className="btn btn-accent manage-btn-action">
                      Edit Details
                    </button>
                    <ManageDeleteButton label={`Delete product: ${item.name}`} onClick={() => setProductToDelete(item)} />
                  </>
                }
              />
            );
          })}
        </ManageList>
      )}

      {/* ─── Centered Modal Form ─── */}
      {showForm && (
        <div
          className="modal-backdrop"
          onClick={() => setShowForm(false)}
          style={{
            position: 'fixed',
            inset: 0,
            zIndex: 1050,
            backgroundColor: 'rgba(15, 23, 42, 0.65)',
            backdropFilter: 'blur(8px)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            padding: '24px 16px',
            overflowY: 'auto',
          }}
        >
          <div
            className="modal-content"
            onClick={(e) => e.stopPropagation()}
            style={{
              margin: 'auto',
              width: '100%',
              maxWidth: '680px',
              backgroundColor: '#ffffff',
              borderRadius: '24px',
              boxShadow: '0 25px 50px -12px rgba(15, 23, 42, 0.25), 0 0 0 1px rgba(226, 232, 240, 0.9)',
              overflow: 'hidden',
              display: 'flex',
              flexDirection: 'column',
              maxHeight: 'min(92vh, 860px)',
              padding: 0,
              animation: 'modalPop 0.22s cubic-bezier(0.16, 1, 0.3, 1)',
            }}
          >
            {/* Sticky Header */}
            <div
              style={{
                padding: '20px 24px',
                borderBottom: '1px solid #f1f5f9',
                backgroundColor: '#ffffff',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: '16px',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: '14px' }}>
                <div
                  style={{
                    width: '46px',
                    height: '46px',
                    borderRadius: '14px',
                    backgroundColor: '#f0fdf4',
                    border: '1px solid #bbf7d0',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    fontSize: '24px',
                    flexShrink: 0,
                  }}
                >
                  {currentCatConfig?.icon || <Icon name="package" />}
                </div>
                <div>
                  <h2 style={{ fontSize: '20px', fontWeight: 800, color: '#0f172a', margin: 0, lineHeight: 1.2 }}>
                    {editingId ? 'Edit Supply Product' : 'Add New Supply Product'}
                  </h2>
                  <p style={{ fontSize: '13px', color: '#64748b', margin: '4px 0 0 0' }}>
                    {editingId
                      ? 'Update the price, stock, or details of this inventory item.'
                      : 'List supplies, feeds, veterinary biologics, or tools for local farmers.'}
                  </p>
                </div>
              </div>

              <CloseButton onClick={() => setShowForm(false)} label="Close" />
            </div>

            {/* Scrollable Form Body */}
            <form onSubmit={handleSaveProduct} style={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0 }}>
              <div style={{ padding: '24px', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '20px' }}>
                {/* Category Picker */}
                <div>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                    Product Category <span style={{ color: '#dc2626' }}>*</span>
                  </label>
                  <select
                    value={category}
                    onChange={(e) => handleCategoryChange(e.target.value as SupplyCategory)}
                    style={{
                      width: '100%',
                      padding: '11px 14px',
                      borderRadius: '12px',
                      border: '1.5px solid #cbd5e1',
                      backgroundColor: '#fff',
                      fontSize: '14px',
                      fontWeight: 600,
                      color: '#0f172a',
                      outline: 'none',
                    }}
                  >
                    {SUPPLY_CATEGORIES.map((c) => (
                      <option key={c.key} value={c.key}>
                        {c.icon} {c.label}
                      </option>
                    ))}
                  </select>
                </div>

                {/* Product Name */}
                <div>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                    Product Name & Brand <span style={{ color: '#dc2626' }}>*</span>
                  </label>
                  <input
                    type="text"
                    required
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    placeholder={currentCatConfig?.placeholderName || 'e.g. Complete 14-14-14 Fertilizer 50kg'}
                    style={{
                      width: '100%',
                      padding: '11px 14px',
                      borderRadius: '12px',
                      border: '1.5px solid #cbd5e1',
                      fontSize: '14px',
                      outline: 'none',
                    }}
                  />
                </div>

                {/* Pricing, Stock Quantity & Unit */}
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: '16px' }}>
                  <div>
                    <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                      Price (₱) <span style={{ color: '#dc2626' }}>*</span>
                    </label>
                    <div style={{ position: 'relative' }}>
                      <span style={{ position: 'absolute', left: '12px', top: '50%', transform: 'translateY(-50%)', fontWeight: 700, color: '#64748b' }}>₱</span>
                      <input
                        type="number"
                        min="0"
                        step="any"
                        required
                        value={price}
                        placeholder="0.00"
                        onFocus={() => {
                          if (price === 0) setPrice('');
                        }}
                        onChange={(e) => {
                          const val = e.target.value;
                          if (val === '') {
                            setPrice('');
                          } else {
                            const num = parseFloat(val);
                            setPrice(isNaN(num) ? '' : num);
                          }
                        }}
                        style={{
                          width: '100%',
                          padding: '11px 14px 11px 28px',
                          borderRadius: '12px',
                          border: '1.5px solid #cbd5e1',
                          fontSize: '14px',
                          fontWeight: 700,
                          outline: 'none',
                        }}
                      />
                    </div>
                  </div>

                  <div>
                    <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                      Available Stock <span style={{ color: '#dc2626' }}>*</span>
                    </label>
                    <input
                      type="number"
                      min="0"
                      required
                      value={stockQuantity}
                      placeholder="e.g. 50"
                      onFocus={() => {
                        if (stockQuantity === 0) setStockQuantity('');
                      }}
                      onChange={(e) => {
                        const val = e.target.value;
                        if (val === '') {
                          setStockQuantity('');
                        } else {
                          const num = parseInt(val, 10);
                          setStockQuantity(isNaN(num) ? '' : num);
                        }
                      }}
                      style={{
                        width: '100%',
                        padding: '11px 14px',
                        borderRadius: '12px',
                        border: '1.5px solid #cbd5e1',
                        fontSize: '14px',
                        fontWeight: 700,
                        outline: 'none',
                      }}
                    />
                  </div>

                  <div>
                    <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                      Unit of Sale <span style={{ color: '#dc2626' }}>*</span>
                    </label>
                    <input
                      type="text"
                      required
                      value={unit}
                      onChange={(e) => setUnit(e.target.value)}
                      placeholder="e.g. sack, bag, bottle, piece"
                      style={{
                        width: '100%',
                        padding: '11px 14px',
                        borderRadius: '12px',
                        border: '1.5px solid #cbd5e1',
                        fontSize: '14px',
                        outline: 'none',
                      }}
                    />
                  </div>
                </div>

                {/* Suggested quick unit chips */}
                {currentCatConfig?.suggestedUnits && currentCatConfig.suggestedUnits.length > 0 && (
                  <div style={{ backgroundColor: '#f8fafc', padding: '10px 14px', borderRadius: '12px', border: '1px solid #e2e8f0' }}>
                    <span style={{ fontSize: '12px', fontWeight: 700, color: '#475569', marginRight: '8px' }}>
                      Quick Select Unit:
                    </span>
                    <div style={{ display: 'inline-flex', flexWrap: 'wrap', gap: '6px', marginTop: '4px' }}>
                      {currentCatConfig.suggestedUnits.map((u) => (
                        <button
                          key={u}
                          type="button"
                          onClick={() => setUnit(u)}
                          style={{
                            padding: '4px 10px',
                            borderRadius: '8px',
                            border: unit === u ? '1.5px solid #16a34a' : '1px solid #cbd5e1',
                            backgroundColor: unit === u ? '#f0fdf4' : '#fff',
                            color: unit === u ? '#166534' : '#475569',
                            fontSize: '12px',
                            fontWeight: unit === u ? 700 : 500,
                            cursor: 'pointer',
                            transition: 'all 0.1s ease',
                          }}
                        >
                          {u}
                        </button>
                      ))}
                    </div>
                  </div>
                )}

                {/* Warehouse / Pickup Location */}
                <div>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                    Store / Warehouse Pickup Location
                  </label>
                  <div style={{ position: 'relative' }}>
                    <span style={{ position: 'absolute', left: '12px', top: '50%', transform: 'translateY(-50%)', fontSize: '15px' }}><Icon name="location" /></span>
                    <input
                      type="text"
                      value={location}
                      onChange={(e) => setLocation(e.target.value)}
                      placeholder="e.g. Sayre Highway, Poblacion, Valencia City, Bukidnon"
                      style={{
                        width: '100%',
                        padding: '11px 14px 11px 36px',
                        borderRadius: '12px',
                        border: '1.5px solid #cbd5e1',
                        fontSize: '14px',
                        outline: 'none',
                      }}
                    />
                  </div>
                </div>

                {/* Photo Upload */}
                <div>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                    Product Photo (Recommended)
                  </label>
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept="image/*"
                    onChange={handleImageChange}
                    style={{ display: 'none' }}
                  />

                  {!imagePreview ? (
                    <div
                      onClick={() => fileInputRef.current?.click()}
                      style={{
                        border: '2px dashed #bbf7d0',
                        borderRadius: '16px',
                        padding: '24px 20px',
                        textAlign: 'center',
                        backgroundColor: '#f0fdf4',
                        cursor: 'pointer',
                        transition: 'all 0.2s ease',
                      }}
                      onMouseEnter={(e) => {
                        e.currentTarget.style.borderColor = '#16a34a';
                        e.currentTarget.style.backgroundColor = '#dcfce7';
                      }}
                      onMouseLeave={(e) => {
                        e.currentTarget.style.borderColor = '#bbf7d0';
                        e.currentTarget.style.backgroundColor = '#f0fdf4';
                      }}
                    >
                      <div style={{ fontSize: '32px', marginBottom: '6px' }}><Icon name="camera" /></div>
                      <div style={{ fontWeight: 700, color: '#166534', fontSize: '14px' }}>Click to upload product image</div>
                      <div style={{ fontSize: '12px', color: '#15803d', marginTop: '2px' }}>Supports JPG, PNG, WEBP (Max 10MB)</div>
                    </div>
                  ) : (
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: '16px',
                        padding: '12px 16px',
                        borderRadius: '16px',
                        border: '1.5px solid #bbf7d0',
                        backgroundColor: '#f0fdf4',
                      }}
                    >
                      <img
                        src={imagePreview}
                        alt="Product preview"
                        style={{ width: '72px', height: '72px', borderRadius: '12px', objectFit: 'cover', border: '1px solid #86efac' }}
                      />
                      <div style={{ flex: 1, minWidth: 0 }}>
                        <div style={{ fontWeight: 700, fontSize: '14px', color: '#0f172a', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                          {imageFile?.name || 'Selected product photo'}
                        </div>
                        <div style={{ fontSize: '12px', color: '#16a34a', fontWeight: 600, marginTop: '2px' }}>
                          ✓ Ready to save
                        </div>
                      </div>
                      <div style={{ display: 'flex', gap: '8px' }}>
                        <button
                          type="button"
                          onClick={() => fileInputRef.current?.click()}
                          style={{
                            padding: '6px 12px',
                            borderRadius: '8px',
                            border: '1px solid #cbd5e1',
                            backgroundColor: '#fff',
                            color: '#334155',
                            fontWeight: 600,
                            fontSize: '12px',
                            cursor: 'pointer',
                          }}
                        >
                          Replace
                        </button>
                        <button
                          type="button"
                          onClick={handleRemoveImage}
                          style={{
                            padding: '6px 12px',
                            borderRadius: '8px',
                            border: '1px solid #fecaca',
                            backgroundColor: '#fff',
                            color: '#dc2626',
                            fontWeight: 600,
                            fontSize: '12px',
                            cursor: 'pointer',
                          }}
                        >
                          Remove
                        </button>
                      </div>
                    </div>
                  )}
                </div>

                {/* Description */}
                <div>
                  <label style={{ display: 'block', fontSize: '13px', fontWeight: 700, color: '#1e293b', marginBottom: '8px' }}>
                    Description & Specifications
                  </label>
                  <textarea
                    rows={3}
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                    placeholder="Specify key nutrients, active ingredients, dosage, application recommendations, or compatibility..."
                    style={{
                      width: '100%',
                      padding: '11px 14px',
                      borderRadius: '12px',
                      border: '1.5px solid #cbd5e1',
                      fontSize: '14px',
                      fontFamily: 'inherit',
                      outline: 'none',
                      resize: 'vertical',
                    }}
                  />
                </div>
              </div>

              {/* Sticky Footer */}
              <div
                style={{
                  padding: '16px 24px',
                  borderTop: '1px solid #f1f5f9',
                  backgroundColor: '#f8fafc',
                  display: 'flex',
                  justifyContent: 'flex-end',
                  alignItems: 'center',
                  gap: '12px',
                }}
              >
                <button
                  type="button"
                  onClick={() => setShowForm(false)}
                  disabled={saving}
                  style={{
                    padding: '10px 20px',
                    borderRadius: '12px',
                    border: '1.5px solid #cbd5e1',
                    backgroundColor: '#fff',
                    color: '#475569',
                    fontWeight: 700,
                    fontSize: '14px',
                    cursor: 'pointer',
                  }}
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={saving}
                  style={{
                    padding: '10px 24px',
                    borderRadius: '12px',
                    border: 'none',
                    background: 'linear-gradient(135deg, #16a34a, #15803d)',
                    color: '#fff',
                    fontWeight: 700,
                    fontSize: '14px',
                    cursor: 'pointer',
                    boxShadow: '0 4px 12px rgba(22, 163, 74, 0.25)',
                    display: 'flex',
                    alignItems: 'center',
                    gap: '8px',
                  }}
                >
                  {saving ? 'Saving...' : editingId ? 'Update Product' : 'Add to Inventory'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* UI/UX Expert Destructive Confirmation Modal */}
      <ConfirmDeleteModal
        isOpen={!!productToDelete}
        onClose={() => {
          if (!isDeleting) setProductToDelete(null);
        }}
        onConfirm={handleConfirmDelete}
        item={
          productToDelete
            ? {
              id: productToDelete.id,
              name: productToDelete.name,
              category: productToDelete.category,
              price: productToDelete.price,
              unit: productToDelete.unit,
              stock: productToDelete.stockQuantity,
              image: productToDelete.images?.[0],
              typeLabel: 'Supply Product',
            }
            : null
        }
        title="Delete Supply Product?"
        description="Are you sure you want to delete this supply product from your store inventory? Once removed, buyers and farmers will no longer be able to purchase it."
        confirmText="Yes, Delete Product"
        cancelText="Cancel, Keep Product"
        isDeleting={isDeleting}
      />
    </div>
  );
};
