import React, { useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { billingApi, myBillingApi } from '../api/billing';
import { useAuth } from '../contexts/AuthContext';
import { Icon } from '../components/Icon';
import { InvoiceDocument } from '../components/billing/BillingUi';
import type { Invoice } from '../types/billing';

/** One billing statement on its own page, laid out to be printed or saved as a PDF from the browser's print dialog. */
export const InvoicePage: React.FC = () => {
  const { id = '' } = useParams();
  const { user } = useAuth();
  const navigate = useNavigate();
  const platform = user?.role === 'super_admin';
  const [invoice, setInvoice] = useState<Invoice | null>(null);
  const [failed, setFailed] = useState(false);
  const back = platform ? '/platform/billing' : '/billing';

  useEffect(() => {
    if (!user) return;
    (platform ? billingApi.getInvoice(id) : myBillingApi.getInvoice(id)).then(setInvoice).catch(() => setFailed(true));
  }, [id, platform, user]);

  return (
    <div style={{ padding: '20px 16px 40px', background: 'var(--color-bg, #F8FAFC)', minHeight: '100vh' }}>
      <style>{`@media print { .no-print { display: none !important; } body, html { background: #FFFFFF !important; } article { border: none !important; box-shadow: none !important; } }`}</style>
      <div className="no-print" style={{ maxWidth: 820, margin: '0 auto 14px', display: 'flex', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
        <Link to={back} onClick={(e) => { if (window.history.length > 1) { e.preventDefault(); navigate(-1); } }} className="btn btn-secondary">Back</Link>
        {invoice && <button type="button" className="btn btn-primary" onClick={() => window.print()}><Icon name="file" /> Print or save as PDF</button>}
      </div>
      {failed && <div role="alert" style={{ textAlign: 'center', color: '#991B1B' }}>This billing statement could not be found.</div>}
      {!invoice && !failed && <p role="status" style={{ textAlign: 'center' }}>Loading…</p>}
      {invoice && <InvoiceDocument invoice={invoice} />}
    </div>
  );
};
