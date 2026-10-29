import React, { useEffect, useState } from 'react';
import { programApi, requestErrorMessage } from '../api/program';
import { formatBytes } from '../utils/formatBytes';
import { Icon } from './Icon';

interface ProgramListViewerProps {
  programId: string;
  fileName: string;
  size: number;
  /** Changes when the list is replaced, so the viewer reloads the new file. */
  updatedAt?: string;
}

const buttonStyle: React.CSSProperties = {
  display: 'inline-block',
  padding: '8px 14px',
  borderRadius: '9px',
  border: '1.5px solid var(--color-border, #CBD5E1)',
  background: 'var(--color-surface, #FFFFFF)',
  color: 'var(--color-dark-green, #166534)',
  fontSize: '13px',
  fontWeight: 700,
  textDecoration: 'none',
  cursor: 'pointer',
};

/**
 * Shows a beneficiary-list PDF. The file needs the user's login token, so it is fetched through the API
 * client into a Blob; the object URL is released when the viewer goes away. Phones often render only the
 * first page inside an iframe, which is why "Open in new tab" and "Download" are always offered.
 */
export const ProgramListViewer: React.FC<ProgramListViewerProps> = ({ programId, fileName, size, updatedAt }) => {
  const [url, setUrl] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0); // bumped by "Try again"

  useEffect(() => {
    let cancelled = false;
    let objectUrl: string | null = null;
    setLoading(true);
    setError(null);
    setUrl(null);
    programApi
      .downloadList(programId)
      .then((blob) => {
        if (cancelled) return;
        objectUrl = URL.createObjectURL(blob);
        setUrl(objectUrl);
      })
      .catch(async (e) => {
        const message = await requestErrorMessage(e, 'Could not load the list. Please try again.');
        if (!cancelled) setError(message);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [programId, updatedAt, reloadKey]);

  return (
    <div>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: '8px', marginBottom: '10px' }}>
        <div style={{ flex: 1, minWidth: '180px' }}>
          <div style={{ fontWeight: 800, fontSize: '14px', color: 'var(--color-text, #0F172A)', wordBreak: 'break-word' }}><Icon name="file" /> {fileName}</div>
          <div style={{ fontSize: '12px', color: 'var(--color-text-secondary, #64748B)' }}>
            {formatBytes(size)}
            {updatedAt ? ` · updated ${new Date(updatedAt).toLocaleDateString('en-PH', { dateStyle: 'medium' })}` : ''}
          </div>
        </div>
        {url && (
          <>
            <a href={url} target="_blank" rel="noopener noreferrer" style={buttonStyle}>
              Open in new tab
            </a>
            <a href={url} download={fileName} style={buttonStyle}>
              Download
            </a>
          </>
        )}
      </div>

      {loading && (
        <div role="status" style={{ padding: '36px 12px', textAlign: 'center', color: 'var(--color-text-secondary, #64748B)', fontWeight: 600 }}>
          Loading the list… large files can take a while on mobile data.
        </div>
      )}

      {error && (
        <div role="alert" style={{ padding: '22px 14px', textAlign: 'center', color: '#991B1B', background: '#FEF2F2', border: '1px solid #FECACA', borderRadius: '12px', fontWeight: 600 }}>
          {error}
          <div style={{ marginTop: '10px' }}>
            <button type="button" onClick={() => setReloadKey((k) => k + 1)} style={buttonStyle}>
              Try again
            </button>
          </div>
        </div>
      )}

      {url && (
        <iframe
          src={url}
          title={`Beneficiary list: ${fileName}`}
          style={{ width: '100%', height: '70vh', minHeight: '360px', border: '1.5px solid var(--color-border, #E2E8F0)', borderRadius: '12px', background: '#FFFFFF' }}
        />
      )}
    </div>
  );
};
