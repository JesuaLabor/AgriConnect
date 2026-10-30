import React from 'react';

/**
 * The one column of every Community page (feed, guides, profiles): the title, the tab bar and the content share its left edge. The outer box
 * is the same width and padding as the app's breadcrumb, so that edge lines up with it at every screen width.
 */
export const CommunityShell: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <div className="community-shell">
    <div className="community-col">{children}</div>
  </div>
);
