import React from 'react';

/** What a profile page looks like while it loads, so the page does not jump when the content arrives. */
export const ProfileSkeleton: React.FC = () => (
  <div role="status" aria-label="Loading profile">
    <div className="pf-card">
      <div className="pf-skel" style={{ height: 200, borderRadius: 0 }} />
      <div className="pf-head-wrap">
        <div className="pf-avatar-wrap"><div className="pf-skel" style={{ width: '100%', height: '100%', borderRadius: '50%', border: '5px solid var(--color-surface, #FFFFFF)', boxSizing: 'border-box' }} /></div>
        <div className="pf-skel" style={{ height: 26, width: '40%', marginTop: 14 }} />
        <div className="pf-skel" style={{ height: 16, width: '65%', marginTop: 12 }} />
        <div className="pf-skel" style={{ height: 16, width: '50%', marginTop: 8 }} />
      </div>
    </div>
    <div className="pf-grid">
      <div className="pf-card pf-side-card"><div className="pf-skel" style={{ height: 14, width: '30%' }} /><div className="pf-skel" style={{ height: 14, width: '90%', marginTop: 12 }} /><div className="pf-skel" style={{ height: 14, width: '70%', marginTop: 8 }} /></div>
      <div className="pf-card" style={{ padding: 18 }}><div className="pf-skel" style={{ height: 18, width: '50%' }} /><div className="pf-skel" style={{ height: 14, width: '95%', marginTop: 14 }} /><div className="pf-skel" style={{ height: 14, width: '80%', marginTop: 8 }} /></div>
    </div>
  </div>
);
