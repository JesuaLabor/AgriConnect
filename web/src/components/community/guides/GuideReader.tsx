import React from 'react';
import { Icon } from '../../Icon';
import { Modal } from '../../tenant/TenantUi';
import { getImageUrl } from '../../../api';
import { languageLabel, topicLabel } from '../../../types/guide';
import type { Guide } from '../../../types/guide';

const byline = (g: Guide) => [g.authorName, g.authorPosition, g.scope === 'municipality' ? g.municipality : null].filter(Boolean).join(' · ');

/** A guide, read in full. */
export const GuideReader: React.FC<{ guide: Guide; onClose: () => void }> = ({ guide: g, onClose }) => (
  <Modal title={g.title} subtitle={`${topicLabel(g.topic)} · ${languageLabel(g.language)} · ${g.readMinutes} min read`} onClose={onClose} width={760}
    footer={<button type="button" className="btn btn-secondary" onClick={onClose}>Close</button>}>
    {g.coverUrl && <img loading="lazy" decoding="async" src={getImageUrl(g.coverUrl)} alt="" style={{ width: '100%', maxHeight: 260, objectFit: 'cover', borderRadius: 12, marginBottom: 16 }} />}
    <div style={{ fontSize: 14, color: 'var(--color-text-secondary, #525450)', fontWeight: 600, marginBottom: 16 }}>
      <Icon name="user" /> Prepared by <strong>{byline(g)}</strong>
    </div>
    <p style={{ fontSize: 16, lineHeight: 1.6, marginTop: 0 }}>{g.overview}</p>

    {g.materials.length > 0 && (
      <>
        <h3 style={{ fontSize: 18, marginBottom: 8 }}><Icon name="tools" /> What you need</h3>
        <ul style={{ paddingLeft: 22, lineHeight: 1.6 }}>{g.materials.map((m, i) => <li key={i}>{m}</li>)}</ul>
      </>
    )}

    <h3 style={{ fontSize: 18, marginBottom: 8 }}><Icon name="list" /> Steps</h3>
    <ol style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gap: 12 }}>
      {g.steps.map((s, i) => (
        <li key={i} style={{ padding: 14, borderRadius: 12, border: '1.5px solid var(--color-border, #E2E8F0)' }}>
          <div style={{ fontWeight: 800, marginBottom: 4 }}>{i + 1}. {s.title}</div>
          <div style={{ lineHeight: 1.6, whiteSpace: 'pre-wrap' }}>{s.details}</div>
        </li>
      ))}
    </ol>

    {g.warning && (
      <div style={{ marginTop: 18, padding: 14, borderRadius: 12, background: '#FEF2F2', border: '2px solid #F87171', color: '#7F1D1D' }}>
        <strong style={{ color: '#991B1B' }}><Icon name="warning" /> Safety warning</strong>
        <p style={{ margin: '6px 0 0', lineHeight: 1.5 }}>{g.warning}</p>
      </div>
    )}
  </Modal>
);
