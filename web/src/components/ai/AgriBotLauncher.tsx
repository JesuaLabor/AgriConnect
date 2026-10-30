import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../../contexts/AuthContext';
import { Icon } from '../Icon';
import { AssistantDrawer } from './AssistantDrawer';
import { useAiStatus } from './useAiStatus';

const LAUNCHER_CSS = `
  .agribot-launcher { position: fixed; right: 22px; bottom: 22px; z-index: 900; display: inline-flex; align-items: center; gap: 8px; height: 52px; padding: 0 18px 0 14px; border: none; border-radius: 26px; background: #166534; color: #FFFFFF; font-weight: 800; font-size: 15px; cursor: pointer; box-shadow: 0 8px 22px rgba(14, 74, 39, 0.4); }
  .agribot-launcher:hover, .agribot-launcher:focus-visible { background: #14532D; outline: 3px solid rgba(34, 197, 94, 0.45); outline-offset: 2px; }
  .agribot-launcher.agribot-off { background: #64748B; box-shadow: 0 6px 16px rgba(15, 23, 42, 0.25); }
  .agribot-launcher.agribot-off:hover, .agribot-launcher.agribot-off:focus-visible { background: #475569; outline-color: rgba(100, 116, 139, 0.45); }
  .agribot-why { position: fixed; right: 22px; bottom: 84px; z-index: 901; width: min(340px, calc(100vw - 28px)); padding: 14px 16px; border-radius: 14px; background: var(--color-surface, #FFFFFF); color: var(--color-text, #0F172A); border: 1.5px solid var(--color-border, #E2E8F0); box-shadow: 0 12px 30px rgba(0,0,0,0.2); font-size: 13.5px; line-height: 1.5; }
  @media (max-width: 768px) {
    .agribot-launcher { right: 14px; bottom: calc(var(--bottomnav-height, 64px) + 14px); height: 52px; width: 52px; padding: 0; justify-content: center; border-radius: 50%; }
    .agribot-launcher .agribot-label { display: none; }
    .agribot-why { right: 14px; bottom: calc(var(--bottomnav-height, 64px) + 76px); }
  }
`;

/**
 * AgriBot: the floating button in the bottom-right corner that opens the assistant. It exists only for a person the server says may
 * use it: the admin, staff the admin allowed, and members of a role the admin switched on, once the municipality has connected
 * and switched on its AI provider.
 */
export const AgriBotLauncher: React.FC = () => {
  const { user } = useAuth();
  const status = useAiStatus(user?.role);
  const [open, setOpen] = useState(false);
  const [why, setWhy] = useState(false);
  if (!user) return null;
  // Allowed but not usable yet (nothing connected, switched off, the plan): show a muted button that says what is missing, so
  // nobody is left wondering why it is not there. People who may not use it see nothing.
  if (!status.available) {
    if (!status.eligible) return null;
    return (
      <>
        <style>{LAUNCHER_CSS}</style>
        <button type="button" className="agribot-launcher agribot-off" onClick={() => setWhy((v) => !v)} aria-label="AgriBot is not ready" aria-expanded={why} title="AgriBot is not ready yet">
          <span style={{ fontSize: 20, display: 'inline-flex' }}><Icon name="sparkles" /></span>
          <span className="agribot-label">AgriBot</span>
        </button>
        {why && (
          <div role="dialog" aria-label="Why AgriBot is not ready" className="agribot-why">
            <strong style={{ display: 'block', marginBottom: 4 }}>AgriBot is not ready yet</strong>
            <span>{status.reason}</span>
            {(user.role === 'tenant_admin' || user.role === 'super_admin') && <div style={{ marginTop: 8 }}><Link to="/settings" onClick={() => setWhy(false)}>Open Settings</Link></div>}
            <button type="button" onClick={() => setWhy(false)} className="btn btn-secondary" style={{ marginTop: 8, padding: '4px 12px', fontSize: 12 }}>Close</button>
          </div>
        )}
      </>
    );
  }

  return (
    <>
      <style>{LAUNCHER_CSS}</style>
      {!open && (
        <button type="button" className="agribot-launcher" onClick={() => setOpen(true)} title="AgriBot">
          <span style={{ fontSize: 20, display: 'inline-flex' }}><Icon name="sparkles" /></span>
          {/* the name is built from the visible text (WCAG 2.5.3), with a visually hidden verb in front */}
          <span style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)', whiteSpace: 'nowrap' }}>Open </span>
          <span className="agribot-label">AgriBot</span>
        </button>
      )}
      {open && <AssistantDrawer onClose={() => setOpen(false)} status={status} />}
    </>
  );
};
