import React from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import { Icon, type IconName } from '../components/Icon';
import { moreFor } from '../utils/tabs';
import './pf.css';

/** The More tab: every screen that is not one of the role's bottom tabs. */
export const MoreScreen: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  return (
    <div>
      <div className="top-bar"><div className="top-bar-title">More</div></div>
      <div className="scroll-content">
        <ul className="pf-hits" style={{ gap: 8 }}>
          {moreFor(user?.role).map((i) => (
            <li key={i.path}>
              <button className="more-item" onClick={() => navigate(i.path)}>
                <span aria-hidden="true"><Icon name={i.icon as IconName} /></span>
                <span style={{ minWidth: 0 }}><span className="pf-title" style={{ display: 'block' }}>{i.label}</span>{i.desc && <span className="pf-meta" style={{ display: 'block' }}>{i.desc}</span>}</span>
              </button>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
};
