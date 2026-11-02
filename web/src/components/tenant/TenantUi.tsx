import React, { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { InviteResult } from '../../types/tenant';

import { CloseButton } from '../CloseButton';
/**
 * Dialog with a fixed header and an optional fixed footer (for the primary actions), so only the form scrolls and
 * the buttons never leave the screen. On phones it becomes a bottom sheet. Escape and the close button close it;
 * with confirmClose (unsaved input) they open an in-app "Discard changes?" prompt first and a click outside does
 * nothing, so typing is never lost by accident.
 */
export const Modal: React.FC<{
  title: string;
  subtitle?: string;
  onClose: () => void;
  children: React.ReactNode;
  /** Buttons for the fixed footer. A function receives the dialog's own close request (which asks first when there are unsaved changes), for a Cancel button. */
  footer?: React.ReactNode | ((requestClose: () => void) => React.ReactNode);
  width?: number;
  confirmClose?: boolean;
}> = ({ title, subtitle, onClose, children, footer, width = 560, confirmClose = false }) => {
  const titleId = useId();
  const askId = useId();
  const [asking, setAsking] = useState(false); // the "Discard changes?" prompt is open
  const returnFocus = useRef<HTMLElement | null>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  const askRef = useRef<HTMLDivElement>(null);

  // Keyboard and screen-reader behavior of a dialog: focus moves into it when it opens, Tab stays inside it (inside the "Discard?"
  // prompt while that is open), and focus goes back to what opened it when it closes.
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const dialog = dialogRef.current;
    if (dialog && !dialog.contains(document.activeElement)) {
      const first = dialog.querySelector<HTMLElement>('.tui-body input:not([type=hidden]), .tui-body select, .tui-body textarea');
      (first ?? dialog).focus();
    }
    return () => {
      if (opener && document.contains(opener)) opener.focus();
    };
  }, []);

  useEffect(() => {
    const trap = (e: KeyboardEvent) => {
      if (e.key !== 'Tab') return;
      const layer = asking ? askRef.current : dialogRef.current;
      if (!layer) return;
      const items = Array.from(layer.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'))
        .filter((el) => el.offsetParent !== null || el === document.activeElement);
      if (items.length === 0) { e.preventDefault(); layer.focus(); return; }
      const first = items[0];
      const last = items[items.length - 1];
      const active = document.activeElement as HTMLElement | null;
      if (!layer.contains(active)) { e.preventDefault(); first.focus(); }
      else if (e.shiftKey && (active === first || active === layer)) { e.preventDefault(); last.focus(); }
      else if (!e.shiftKey && active === last) { e.preventDefault(); first.focus(); }
    };
    document.addEventListener('keydown', trap);
    return () => document.removeEventListener('keydown', trap);
  }, [asking]);

  const requestClose = useCallback(() => {
    if (!confirmClose) {
      onClose();
      return;
    }
    returnFocus.current = document.activeElement as HTMLElement | null;
    setAsking(true);
  }, [confirmClose, onClose]);

  const keepEditing = useCallback(() => {
    setAsking(false);
    setTimeout(() => returnFocus.current?.focus(), 0); // back to the field they were typing in
  }, []);

  useEffect(() => {
    // Escape closes the prompt first; a second Escape then asks again, never discards by itself.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (asking) keepEditing();
      else requestClose();
    };
    document.addEventListener('keydown', onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.removeEventListener('keydown', onKey);
      document.body.style.overflow = prev;
    };
  }, [asking, requestClose, keepEditing]);

  return (
    <div className="tui-backdrop" onMouseDown={(e) => e.target === e.currentTarget && !confirmClose && onClose()}>
      <style>{`
        .tui-backdrop { position: fixed; inset: 0; background: rgba(15,23,42,0.5); z-index: 10000; /* above the install prompt (9999), below toasts (99999) */ display: flex; align-items: center; justify-content: center; padding: 16px; }
        .tui-dialog { background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); display: flex; flex-direction: column; max-height: min(92vh, 900px); border-radius: 18px; box-shadow: 0 20px 50px rgba(0,0,0,0.25); overflow: hidden; }
        .tui-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; padding: 20px 22px 14px; border-bottom: 1px solid var(--color-border, #E2E8F0); }
        .tui-body { overflow-y: auto; padding: 18px 22px; flex: 1 1 auto; }
        .tui-foot { display: flex; justify-content: flex-end; align-items: center; gap: 10px; flex-wrap: wrap; padding: 14px 22px; border-top: 1px solid var(--color-border, #E2E8F0); background: var(--color-surface, #FFFFFF); }
        .tui-body .form-input { width: 100%; box-sizing: border-box; padding: 10px 12px; min-height: 44px; font-size: 15px; border-radius: 10px; }
        .tui-ask-backdrop { position: fixed; inset: 0; background: rgba(15,23,42,0.4); display: flex; align-items: center; justify-content: center; padding: 16px; }
        .tui-ask { background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); width: min(400px, 100%); border-radius: 16px; padding: 22px; border: 1px solid var(--color-border, #E2E8F0); box-shadow: 0 20px 50px rgba(0,0,0,0.35); }
        .tui-ask-actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 18px; flex-wrap: wrap; }
        @media (max-width: 640px) {
          .tui-backdrop { align-items: flex-end; padding: 0; }
          .tui-dialog { width: 100% !important; max-height: 94dvh; border-radius: 18px 18px 0 0; }
          .tui-foot > button { flex: 1 1 0; }
          .tui-ask-backdrop { align-items: flex-end; padding: 0; }
          .tui-ask { width: 100%; border-radius: 18px 18px 0 0; padding-bottom: 26px; }
          .tui-ask-actions { flex-direction: column-reverse; }
          .tui-ask-actions > button { width: 100%; }
        }
      `}</style>
      <div ref={dialogRef} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby={titleId} className="tui-dialog" style={{ width: `min(${width}px, 100%)`, outline: 'none' }} inert={asking}>
        <div className="tui-head">
          <div style={{ minWidth: 0 }}>
            <h2 id={titleId} style={{ fontSize: '18px', fontWeight: 800, margin: 0, overflowWrap: 'anywhere' }}>{title}</h2>
            {subtitle && <p style={{ fontSize: '13px', color: 'var(--color-text-secondary, #64748B)', margin: '4px 0 0 0', overflowWrap: 'anywhere' }}>{subtitle}</p>}
          </div>
          <CloseButton onClick={requestClose} label="Close" />
        </div>
        <div className="tui-body">{children}</div>
        {footer && <div className="tui-foot">{typeof footer === 'function' ? footer(requestClose) : footer}</div>}
      </div>

      {asking && (
        <div className="tui-ask-backdrop" onMouseDown={(e) => e.target === e.currentTarget && keepEditing()}>
          <div ref={askRef} tabIndex={-1} role="alertdialog" aria-modal="true" aria-labelledby={`${askId}-t`} aria-describedby={`${askId}-d`} className="tui-ask">
            <h3 id={`${askId}-t`} style={{ margin: 0, fontSize: '17px', fontWeight: 800 }}>Discard your changes?</h3>
            <p id={`${askId}-d`} style={{ margin: '8px 0 0 0', fontSize: '14px', lineHeight: 1.5, color: 'var(--color-text-secondary, #64748B)' }}>
              You haven’t saved yet. If you close now, what you typed will be lost.
            </p>
            <div className="tui-ask-actions">
              <button type="button" onClick={onClose} className="btn" style={{ background: 'transparent', border: '1.5px solid #FCA5A5', color: '#B91C1C' }}>
                Discard
              </button>
              <button type="button" onClick={keepEditing} className="btn btn-primary" autoFocus>
                Keep editing
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};

/** A labelled form field with an optional hint and an inline error (shown under the input, announced to screen readers). */
export const FormField: React.FC<{ label: string; htmlFor: string; required?: boolean; hint?: string; error?: string; children: React.ReactNode }> = ({ label, htmlFor, required, hint, error, children }) => (
  <div style={{ marginBottom: '14px' }}>
    <label htmlFor={htmlFor} style={{ display: 'block', fontSize: '13px', fontWeight: 700, margin: '0 0 6px 0', color: 'var(--color-text, #0F172A)' }}>
      {label}
      {required && <span aria-hidden="true" style={{ color: '#DC2626', marginLeft: '3px' }}>*</span>}
    </label>
    {children}
    {error ? (
      <div id={`${htmlFor}-err`} role="alert" style={{ marginTop: '5px', fontSize: '12px', fontWeight: 600, color: '#DC2626' }}>{error}</div>
    ) : (
      hint && <div id={`${htmlFor}-hint`} style={{ marginTop: '5px', fontSize: '12px', color: 'var(--color-text-secondary, #64748B)' }}>{hint}</div>
    )}
  </div>
);

const STATUS_STYLE: Record<string, { bg: string; fg: string; label: string }> = {
  active: { bg: '#DCFCE7', fg: '#166534', label: 'Active' },
  trial: { bg: '#DBEAFE', fg: '#1E40AF', label: 'Trial' },
  suspended: { bg: '#FEF3C7', fg: '#92400E', label: 'Suspended' },
  deactivated: { bg: '#E5E7EB', fg: '#374151', label: 'Deactivated' },
  cancelled: { bg: '#FEE2E2', fg: '#991B1B', label: 'Cancelled' },
  approved: { bg: '#DCFCE7', fg: '#166534', label: 'Active' },
  pending: { bg: '#FEF3C7', fg: '#92400E', label: 'Pending' },
  rejected: { bg: '#FEE2E2', fg: '#991B1B', label: 'Rejected' },
};

export const StatusChip: React.FC<{ status: string; label?: string }> = ({ status, label }) => {
  const s = STATUS_STYLE[status] ?? { bg: '#E2E8F0', fg: '#334155', label: status };
  return (
    <span style={{ display: 'inline-block', padding: '3px 10px', borderRadius: '20px', fontSize: '12px', fontWeight: 700, background: s.bg, color: s.fg }}>
      {label ?? s.label}
    </span>
  );
};

/** Shows what happened to an invitation. When no email could be sent, the link is shown so it can be shared directly. */
export const InviteOutcome: React.FC<{ result: InviteResult }> = ({ result }) => {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(result.inviteLink || '');
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      /* clipboard blocked: the link is selectable in the box */
    }
  };
  if (result.status === 'failed') {
    return <div role="alert" style={{ padding: '10px 12px', borderRadius: '10px', background: '#FEF2F2', color: '#991B1B', fontSize: '13px', fontWeight: 600 }}>{result.email}: {result.error}</div>;
  }
  return (
    <div style={{ padding: '10px 12px', borderRadius: '10px', background: '#F0FDF4', border: '1px solid #BBF7D0', color: '#166534', fontSize: '13px' }}>
      <div style={{ fontWeight: 700 }}>
        {result.status === 'approved' ? `${result.email} had already registered, so the account was approved. No invitation was needed.` : result.inviteLink ? `Account created for ${result.email}. No email was sent.` : `Invitation emailed to ${result.email}.`}
      </div>
      {result.error && <div style={{ marginTop: '4px' }}>{result.error}</div>}
      {result.inviteLink && (
        <div style={{ marginTop: '8px' }}>
          <div style={{ fontSize: '12px', marginBottom: '4px' }}>Share this single-use link (valid 72 hours) with them directly:</div>
          <div style={{ display: 'flex', gap: '6px' }}>
            <input readOnly value={result.inviteLink} onFocus={(e) => e.currentTarget.select()} aria-label="Invitation link" style={{ flex: 1, minWidth: 0, padding: '7px 9px', borderRadius: '8px', border: '1px solid #86EFAC', fontSize: '12px', background: '#FFFFFF', color: '#0F172A' }} />
            <button type="button" className="btn btn-secondary" onClick={copy} style={{ padding: '6px 12px', fontSize: '12px' }}>
              {copied ? 'Copied' : 'Copy'}
            </button>
          </div>
        </div>
      )}
    </div>
  );
};
