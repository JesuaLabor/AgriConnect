import React, { useEffect, useState } from 'react';
import { aiPlatformApi } from '../../api/ai';
import { useToast } from '../../contexts/ToastContext';
import type { AiPlatformState } from '../../types/ai';

/** The Platform Admin's view of one municipality's AI assistant: whether it is connected and used, and the switch. No key, no conversations. */
export const AiPlatformPanel: React.FC<{ tenantId: string }> = ({ tenantId }) => {
  const { success, error: toastError } = useToast();
  const [state, setState] = useState<AiPlatformState | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    aiPlatformApi.state(tenantId).then(setState).catch(() => setState(null));
  }, [tenantId]);

  const flip = async (disabled: boolean) => {
    setBusy(true);
    try {
      setState(await aiPlatformApi.setDisabled(tenantId, disabled));
      success(disabled ? 'Assistant switched off' : 'Assistant allowed again', disabled ? 'This municipality can no longer use it.' : 'The municipality can use it again.');
    } catch (e: any) {
      toastError('Could not change it', e?.response?.data?.error || 'Please try again.');
    } finally {
      setBusy(false);
    }
  };

  if (!state) return null;
  const line = state.connected
    ? `${state.enabled ? 'In use' : 'Connected, switched off by the municipality'}: ${state.provider}, model ${state.model}. ${state.tokens30d.toLocaleString('en-PH')} tokens in 30 days.`
    : 'Not connected.';
  return (
    <section aria-label="AI assistant">
      <h3 style={{ fontSize: '14px', fontWeight: 800, margin: '18px 0 8px 0' }}>AI assistant</h3>
      <p style={{ margin: '0 0 8px', fontSize: '13px', color: 'var(--color-text-secondary, #64748B)' }}>
        {line} {!state.planAllows && 'Its plan does not include the assistant.'} {state.disabledByPlatform && 'You switched it off for this municipality.'}
      </p>
      {state.disabledByPlatform ? (
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => flip(false)}>Allow the assistant again</button>
      ) : (
        <button type="button" className="btn" disabled={busy} onClick={() => flip(true)} style={{ border: '1.5px solid #FCA5A5', color: '#B91C1C', background: 'transparent' }}>Switch the assistant off for this municipality</button>
      )}
    </section>
  );
};
