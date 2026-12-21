interface Props {
  onClick: () => void;
  loading: boolean;
  label?: string;
}

/** The "Load more" button under a paged list (the server answers one page at a time). */
export function LoadMoreButton({ onClick, loading, label = 'Load more' }: Props) {
  return (
    <div style={{ textAlign: 'center', margin: '16px 0' }}>
      <button type="button" className="btn btn-secondary" onClick={onClick} disabled={loading} style={{ cursor: loading ? 'wait' : 'pointer' }}>
        {loading ? 'Loading…' : label}
      </button>
    </div>
  );
}
