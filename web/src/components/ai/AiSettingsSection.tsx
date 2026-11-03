import React, { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { aiSettingsApiFor } from '../../api/ai';
import { useToast } from '../../contexts/ToastContext';
import type { AiSettings, AiTestResult, AiUsage } from '../../types/ai';
import { formatDate } from '../../utils/formatDate';
import { Icon } from '../Icon';
import { AI_STATUS_CHANGED } from './useAiStatus';

const apiError = (e: any, fallback: string): string => e?.response?.data?.error || fallback;
const note: React.CSSProperties = { fontSize: 13, color: '#525450', lineHeight: 1.55, margin: '4px 0 0' };
const label: React.CSSProperties = { display: 'block', fontSize: 13, fontWeight: 700, margin: '0 0 6px', color: '#0F172A' };
const fieldBox: React.CSSProperties = { marginBottom: 14 };

/** Settings of the Municipal/City Admin: connect their own AI provider, test it, switch it on, see what it costs in tokens. */
export const AiSettingsSection: React.FC<{ platform?: boolean }> = ({ platform = false }) => {
  const aiSettingsApi = React.useMemo(() => aiSettingsApiFor(platform), [platform]);
  const { success, error: toastError } = useToast();
  const [view, setView] = useState<AiSettings | null>(null);
  const [failed, setFailed] = useState(false);
  const [usage, setUsage] = useState<AiUsage | null>(null);
  const [preset, setPreset] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [model, setModel] = useState('');
  const [apiKey, setApiKey] = useState('');
  const [cap, setCap] = useState('');
  const [memberRoles, setMemberRoles] = useState<string[]>([]);
  const [memberCap, setMemberCap] = useState('');
  const [keepDays, setKeepDays] = useState('');
  const [busy, setBusy] = useState(false);
  const [test, setTest] = useState<AiTestResult | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);

  const adopt = useCallback((v: AiSettings) => {
    setView(v);
    setPreset(v.preset ?? '');
    setBaseUrl(v.baseUrl ?? '');
    setModel(v.model ?? '');
    setCap(String(v.dailyTokenCap));
    setKeepDays(String(v.retentionDays));
    setMemberRoles(v.memberRoles ?? []);
    setMemberCap(String(v.memberDailyTokenCap));
    setApiKey('');
    window.dispatchEvent(new Event(AI_STATUS_CHANGED));
  }, []);

  const load = useCallback(async () => {
    try {
      adopt(await aiSettingsApi.get());
      setFailed(false);
      aiSettingsApi.usage().then(setUsage).catch(() => setUsage(null));
    } catch {
      setFailed(true);
    }
  }, [adopt, aiSettingsApi]);

  useEffect(() => {
    load();
  }, [load]);

  if (failed) return <div role="alert" style={{ fontSize: 14, color: '#991B1B' }}>The AI assistant settings could not be loaded.</div>;
  if (!view) return <p role="status" style={{ fontSize: 14 }}>Loading…</p>;

  const chosen = view.presets.find((p) => p.key === preset);
  const custom = preset === 'custom';

  const saveAndTest = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!preset || !model.trim()) {
      toastError('Incomplete', 'Choose the provider and enter the model name.');
      return;
    }
    if (!view.hasKey && !apiKey.trim()) {
      toastError('Incomplete', 'Enter the API key.');
      return;
    }
    setBusy(true);
    setTest(null);
    try {
      const payload: Parameters<typeof aiSettingsApi.save>[0] = { preset, model: model.trim(), dailyTokenCap: Number(cap) || undefined, retentionDays: Number(keepDays) || undefined };
      if (custom) payload.baseUrl = baseUrl.trim();
      if (apiKey.trim()) payload.apiKey = apiKey.trim();
      adopt(await aiSettingsApi.save(payload));
      const result = await aiSettingsApi.test();
      setTest(result);
      await load();
      if (result.ok) success('Connected', result.supportsTools ? 'The connection works and the model can look things up.' : 'The connection works. This model cannot look things up, so it will only explain the platform.');
      else toastError('The test failed', result.error || 'Check the key, the model name and the address.');
    } catch (err: any) {
      toastError('Could not save', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const saveMembers = async () => {
    setBusy(true);
    try {
      adopt(await aiSettingsApi.save({ memberRoles, memberDailyTokenCap: Number(memberCap) || undefined }));
      success('Saved', memberRoles.length ? 'Those members can now ask the assistant, after accepting the notice.' : 'Members cannot use the assistant.');
    } catch (err: any) {
      toastError('Could not save', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const toggleRole = (role: string) => setMemberRoles((r) => (r.includes(role) ? r.filter((x) => x !== role) : [...r, role]));

  const toggle = async (enabled: boolean) => {
    setBusy(true);
    try {
      adopt(await aiSettingsApi.save({ enabled }));
      success(enabled ? 'Assistant switched on' : 'Assistant switched off', enabled ? 'You and any staff you allow can open it from the header.' : 'Nobody can use it until you switch it on again.');
    } catch (err: any) {
      toastError('Could not change it', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    setBusy(true);
    try {
      await aiSettingsApi.remove();
      setConfirmRemove(false);
      setTest(null);
      await load();
      success('Connection removed', 'The stored API key was deleted.');
    } catch (err: any) {
      toastError('Could not remove it', apiError(err, 'Please try again.'));
    } finally {
      setBusy(false);
    }
  };

  const status = !view.available ? { text: 'Not available', color: '#92400E', bg: '#FEF3C7' }
    : view.enabled ? { text: 'Switched on', color: '#166534', bg: '#DCFCE7' }
    : view.connected && view.lastTestOk ? { text: 'Connected, switched off', color: '#1E40AF', bg: '#DBEAFE' }
    : view.connected ? { text: 'Test failed', color: '#991B1B', bg: '#FEE2E2' }
    : { text: 'Not connected', color: '#334155', bg: '#E2E8F0' };

  return (
    <section aria-label="AgriBot" data-guide="agribot-card">
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', marginBottom: 8 }}>
        <span style={{ fontSize: 13, fontWeight: 700, padding: '3px 10px', borderRadius: 20, background: status.bg, color: status.color }}>{status.text}</span>
        {view.connected && <span style={{ fontSize: 13, color: '#525450' }}>{chosen?.label ?? view.provider}, model {view.model}, key ending {view.keyLast4}</span>}
      </div>
      <p style={note}>
        This is optional and not part of your plan. Connect your own AI provider and your municipality gets an assistant that explains AgriConnect and looks up your own figures, within what each person is allowed to see.
        You pay your provider directly. The assistant can only read; it cannot change anything.
      </p>
      {!view.available && <div role="status" style={{ margin: '12px 0', padding: '10px 12px', borderRadius: 10, background: '#FEF3C7', border: '1px solid #FDE68A', fontSize: 13 }}>{view.unavailableReason}</div>}

      {view.available && (
        <form onSubmit={saveAndTest} noValidate style={{ marginTop: 16 }}>
          <div style={fieldBox}>
            <label htmlFor="ai-preset" style={label}>Provider</label>
            <select id="ai-preset" className="form-input" value={preset} onChange={(e) => setPreset(e.target.value)} style={{ width: '100%' }}>
              {!preset && <option value="">Choose a provider</option>}
              {view.presets.map((p) => <option key={p.key} value={p.key}>{p.label}</option>)}
            </select>
            {preset === 'deepseek' && <p style={note}>DeepSeek runs its servers outside the Philippines. Your municipality decides whether that is acceptable for the questions you send.</p>}
            {preset === 'together' && <p style={note}>Together AI serves Meta’s Llama models. Copy the model name from Together AI’s model list.</p>}
          </div>
          {custom && (
            <div style={fieldBox}>
              <label htmlFor="ai-base" style={label}>Address (https)</label>
              <input id="ai-base" className="form-input" value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder="https://api.example.com/v1" style={{ width: '100%' }} autoComplete="off" />
              <p style={note}>Must be a public https address that speaks the OpenAI chat format. Addresses on private or internal networks are refused.</p>
            </div>
          )}
          <div style={fieldBox}>
            <label htmlFor="ai-model" style={label}>Model</label>
            <input id="ai-model" className="form-input" list="ai-models" value={model} onChange={(e) => setModel(e.target.value)} placeholder="The model name your provider gives you" style={{ width: '100%' }} autoComplete="off" />
            <datalist id="ai-models">{(test?.models ?? []).map((m) => <option key={m} value={m} />)}</datalist>
          </div>
          <div style={fieldBox}>
            <label htmlFor="ai-key" style={label}>API key</label>
            <input id="ai-key" className="form-input" type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)} placeholder={view.hasKey ? `Stored, ending ${view.keyLast4}. Leave empty to keep it.` : 'Paste your API key'} style={{ width: '100%' }} autoComplete="new-password" />
            <p style={note}>Stored encrypted. It is never shown again, not even to you.</p>
          </div>
          <div style={fieldBox}>
            <label htmlFor="ai-cap" style={label}>Daily limit (tokens, for your whole municipality)</label>
            <input id="ai-cap" className="form-input" type="number" min={1000} max={view.maxDailyTokenCap} value={cap} onChange={(e) => setCap(e.target.value)} style={{ width: '100%' }} />
            <p style={note}>When it is reached the assistant pauses until tomorrow.</p>
          </div>
          <div style={fieldBox}>
            <label htmlFor="ai-keep" style={label}>Keep conversations for (days)</label>
            <input id="ai-keep" className="form-input" type="number" min={1} max={view.maxRetentionDays} value={keepDays} onChange={(e) => setKeepDays(e.target.value)} style={{ width: '100%' }} />
            <p style={note}>After this many days each conversation is deleted. The most the platform allows is {view.maxRetentionDays}. E-mail addresses and phone numbers are removed from what is kept.</p>
          </div>
          <button type="submit" className="btn btn-primary" data-guide="agribot-save" disabled={busy}>{busy ? 'Testing…' : 'Save and test connection'}</button>
        </form>
      )}

      {test && (
        <div role="status" style={{ marginTop: 12, padding: '10px 12px', borderRadius: 10, fontSize: 13, background: test.ok ? '#F0FDF4' : '#FEF2F2', border: `1px solid ${test.ok ? '#BBF7D0' : '#FECACA'}`, color: test.ok ? '#166534' : '#991B1B' }}>
          {test.ok ? (test.supportsTools ? 'The connection works and the model can look things up.' : 'The connection works, but this model cannot look things up. It will only explain how the platform works.') : test.error}
        </div>
      )}

      {view.connected && view.available && (
        <div style={{ marginTop: 16, display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
          {view.enabled ? (
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => toggle(false)}>Switch off</button>
          ) : (
            <button type="button" className="btn btn-primary" data-guide="agribot-switch" disabled={busy || !view.lastTestOk} onClick={() => toggle(true)} title={view.lastTestOk ? undefined : 'Test the connection first'}>Switch on</button>
          )}
          {!confirmRemove ? (
            <button type="button" className="btn" disabled={busy} onClick={() => setConfirmRemove(true)} style={{ border: '1.5px solid #FCA5A5', color: '#B91C1C', background: 'transparent' }}>Remove connection</button>
          ) : (
            <span role="alert" style={{ fontSize: 13 }}>
              Delete the stored key and switch the assistant off?{' '}
              <button type="button" className="btn btn-primary" disabled={busy} onClick={remove} style={{ padding: '4px 12px' }}>Yes, remove</button>{' '}
              <button type="button" className="btn btn-secondary" onClick={() => setConfirmRemove(false)} style={{ padding: '4px 12px' }}>Keep it</button>
            </span>
          )}
        </div>
      )}

      <div style={{ marginTop: 20, padding: '14px 16px', borderRadius: 12, background: '#EAF6EE', border: '1px solid rgba(23,107,58,0.15)' }}>
        <div style={{ fontWeight: 800, fontSize: 14, color: '#0E4A27', marginBottom: 4 }}><Icon name="shield" /> What the assistant is given</div>
        <p style={{ ...note, color: '#14532D' }}>
          {platform ? <>What you ask, and the answers to its lookups (platform counts and the list of municipalities), are sent to the provider you chose. AgriBot is <strong>never given personal data</strong>: no names, emails or phone numbers, and it cannot read any municipality’s conversations. This connection is yours alone; municipalities connect their own. You are responsible for your agreement with the provider.</> : <>What you and your staff ask, and the answers to its lookups (counts, programs, prices, recent audit actions), are sent to the provider you chose. In this version the staff assistant is{' '}
          <strong>never given personal data of farmers, buyers or suppliers</strong>: no names, emails or phone numbers. Members who use their own smaller assistant send only what they type, after accepting a notice. Your municipality is responsible for its agreement with the provider.</>}
        </p>
      </div>

      {!platform && <p style={{ ...note, marginTop: 14 }}>
        <strong>Staff:</strong> give a staff member <strong>Use the AI assistant</strong> in <Link to="/team">Team &amp; Invites</Link>.
      </p>}

      {!platform && view.connected && view.available && (
        <fieldset style={{ marginTop: 14, padding: '14px 16px', border: '1.5px solid #E4E2DC', borderRadius: 12 }}>
          <legend style={{ fontSize: 14, fontWeight: 800, padding: '0 6px' }}>Farmers, buyers and suppliers</legend>
          <p style={note}>You decide which kinds of members may ask the assistant. They get a smaller assistant that knows how AgriConnect works and your open programs and market prices, and nothing about them or their accounts. Each member sees a notice and must accept it first, and has a small daily limit of their own.</p>
          <div style={{ display: 'flex', gap: 18, flexWrap: 'wrap', margin: '10px 0' }}>
            {[['farmer', 'Farmers'], ['buyer', 'Buyers'], ['supplier', 'Suppliers']].map(([role, text]) => (
              <label key={role} style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 14, fontWeight: 600 }}>
                <input type="checkbox" checked={memberRoles.includes(role)} onChange={() => toggleRole(role)} /> {text}
              </label>
            ))}
          </div>
          <label htmlFor="ai-mcap" style={label}>Daily limit for each member (tokens)</label>
          <input id="ai-mcap" className="form-input" type="number" min={500} max={50000} value={memberCap} onChange={(e) => setMemberCap(e.target.value)} style={{ width: '100%', maxWidth: 240 }} />
          <p style={note}>These questions count towards your municipality’s daily limit and your provider’s bill. Members’ words go to your provider, so do not switch this on without telling your members.</p>
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={saveMembers} style={{ marginTop: 10 }}>Save who can use it</button>
        </fieldset>
      )}

      {usage && (
        <div style={{ marginTop: 16 }}>
          <div style={{ fontWeight: 800, fontSize: 14, marginBottom: 6 }}>Usage</div>
          <p style={note}>
            Today {usage.todayTokens.toLocaleString('en-PH')} of {usage.dailyTokenCap.toLocaleString('en-PH')} tokens. This month: {usage.monthMessages} message{usage.monthMessages === 1 ? '' : 's'}, {usage.monthTokens.toLocaleString('en-PH')} tokens.
            {(usage.actions?.record_price ?? 0) > 0 && ` Prices recorded through AgriBot after a confirmation: ${usage.actions?.record_price}.`}
          </p>
          {usage.users.length > 0 && (
            <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: 6, fontSize: 13 }}>
              <thead><tr style={{ textAlign: 'left', color: '#525450', fontSize: 11, textTransform: 'uppercase' }}><th style={{ padding: '4px 6px' }}>Person</th><th>Messages</th><th>Tokens</th></tr></thead>
              <tbody>{usage.users.map((u) => <tr key={u.name} style={{ borderTop: '1px solid #E4E2DC' }}><td style={{ padding: '6px' }}>{u.name}</td><td>{u.messages}</td><td>{u.tokens.toLocaleString('en-PH')}</td></tr>)}</tbody>
            </table>
          )}
          {view.lastTestAt && <p style={{ ...note, marginTop: 8 }}>Last tested {formatDate(view.lastTestAt)}.</p>}
        </div>
      )}
    </section>
  );
};
