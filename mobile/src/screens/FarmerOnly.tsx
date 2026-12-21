import React from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';

/** Programs and My Farms are for farmer accounts; any other role sees this and no data call is made. */
export const FarmerOnly: React.FC<{ title: string; children: React.ReactNode }> = ({ title, children }) => {
  const { user } = useAuth();
  const navigate = useNavigate();
  if (user?.role === 'farmer') return <>{children}</>;
  return (
    <div>
      <div className="top-bar">
        <button className="back-btn" onClick={() => navigate('/dashboard')}><span aria-hidden="true">←</span> Home</button>
        <div className="top-bar-title">{title}</div>
        <span style={{ width: 70 }} />
      </div>
      <div className="scroll-content"><div className="empty-card" role="status"><div className="empty-title">This screen is for farmer accounts. Staff use the website.</div></div></div>
    </div>
  );
};
