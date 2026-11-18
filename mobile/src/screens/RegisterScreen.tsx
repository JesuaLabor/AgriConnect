import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../contexts/AuthContext';
import type { Role } from '../types/auth';
import { Spinner } from '../components/Spinner';
import { PrivacyCheckbox } from '../components/PrivacyCheckbox';
import { LocationPicker } from '../components/LocationPicker';
import { Icon } from '../components/Icon';
import { RoleIcon } from '../components/RoleIcon';

const roles: { role: Role; label: string; icon: React.ReactNode; desc: string }[] = [
  { role: 'farmer', label: 'Farmer', icon: <RoleIcon role="farmer" size={40} />, desc: 'Sell produce & access market rates' },
  { role: 'buyer', label: 'Buyer', icon: <RoleIcon role="buyer" size={40} />, desc: 'Source fresh crops from local farms' },
  { role: 'supplier', label: 'Supplier', icon: <RoleIcon role="supplier" size={40} />, desc: 'Sell seeds, fertilizers & machinery' },
];

export const RegisterScreen: React.FC = () => {
  const { register } = useAuth();
  const navigate = useNavigate();

  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [firstName, setFirstName] = useState('');
  const [lastName, setLastName] = useState('');
  const [region, setRegion] = useState('');
  const [province, setProvince] = useState('');
  const [municipality, setMunicipality] = useState('');
  const [barangay, setBarangay] = useState('');
  const [locationCode, setLocationCode] = useState('');

  const [role, setRole] = useState<Role>('farmer');
  const [error, setError] = useState('');
  const [accepted, setAccepted] = useState(false);
  const [loading, setLoading] = useState(false);
  const [submittedPending, setSubmittedPending] = useState(false);

  const handleRegister = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!email || !password || !firstName || !lastName) {
      setError('Please fill in all required fields.'); return;
    }
    if (password.length < 8) {
      setError('password must be at least 8 characters.'); return;
    }
    if (!locationCode || !municipality || !barangay) {
      setError('Please choose your region, city or municipality, and barangay.'); return;
    }
    if (!accepted) {
      setError('Please read and accept the privacy notice to register.'); return;
    }
    setError('');
    setLoading(true);

    try {
      const res = await register({ email, password, role, firstName, lastName, region, province, municipality, barangay, locationCode, acceptPrivacy: accepted });
      if (res.token) {
        navigate('/dashboard');
      } else {
        setSubmittedPending(true);
      }
    } catch (err: unknown) {
      const e = err as { code?: string; message?: string; response?: { data?: { error?: string } } };
      if (e.code === 'ECONNABORTED' || e.message === 'Network Error' || !e.response) {
        setError('Cannot reach server. Make sure the backend is running and accessible.');
      } else {
        setError(e.response?.data?.error || 'Registration failed. Please try again.');
      }
    } finally {
      setLoading(false);
    }
  };

  if (submittedPending) {
    // Staff accounts are created by a municipality's administrator, so everyone here is approved by LGU staff.
    const approverText = `LGU Staff of ${municipality || region}`;

    return (
      <div className="auth-root">
        <div className="auth-header">
          <div className="auth-logo-mark"><Icon name="pending" /></div>
          <div className="auth-app-name">Application Submitted</div>
          <div className="auth-tagline">Pending Approval</div>
        </div>

        <div className="auth-card" style={{ textAlign: 'center' }}>
          <p style={{ color: 'var(--color-text-muted)', fontSize: '14px', lineHeight: 1.5, marginBottom: '20px' }}>
            Your account application for{' '}
            <strong>Brgy. {barangay}, {municipality}, {province} ({region})</strong> has been submitted.
            <br /><br />
            It is currently pending approval by the <strong>{approverText}</strong>.
          </p>

          <button className="btn btn-primary" onClick={() => navigate('/login')}>
            Go to Sign In
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="auth-root">
      <div className="auth-header">
        <div className="auth-logo-mark"><Icon name="crop" /></div>
        <div className="auth-app-name">AgriConnect</div>
        <div className="auth-tagline">Join the Philippine agricultural community</div>
      </div>

      <form className="auth-card" onSubmit={handleRegister} noValidate>
        <div className="auth-card-title">Create your account</div>
        <div className="auth-card-subtitle">Choose a role to get started</div>

        {error && <div className="error-box">{error}</div>}

        {/* Role selector */}
        <label className="label">Your role</label>
        <div className="role-grid">
          {roles.map((r) => (
            <button
              key={r.role}
              type="button"
              className={`role-card ${role === r.role ? 'selected' : ''}`}
              onClick={() => setRole(r.role)}
            >
              <span className="role-icon">{r.icon}</span>
              <div className="role-label">{r.label}</div>
              <div className="role-desc">{r.desc}</div>
            </button>
          ))}
        </div>

        {/* Name row */}
        <div className="field-row">
          <div className="field">
            <label className="label" htmlFor="reg-first">First name</label>
            <input
              id="reg-first"
              className="input"
              type="text"
              value={firstName}
              onChange={(e) => setFirstName(e.target.value)}
              placeholder="Juan"
              autoComplete="given-name"
            />
          </div>
          <div className="field">
            <label className="label" htmlFor="reg-last">Last name</label>
            <input
              id="reg-last"
              className="input"
              type="text"
              value={lastName}
              onChange={(e) => setLastName(e.target.value)}
              placeholder="dela Cruz"
              autoComplete="family-name"
            />
          </div>
        </div>

        {/* Cascading Location */}
        <div style={{ padding: '14px', borderRadius: '10px', backgroundColor: 'var(--color-surface, #f8fafc)', border: '1px solid var(--color-border, #e2e8f0)', marginBottom: '6px' }}>
          <div style={{ fontSize: '12px', fontWeight: 700, color: 'var(--color-text)', marginBottom: '10px' }}>
            <Icon name="location" /> Your LGU Jurisdiction
          </div>

          <LocationPicker
            region={region}
            province={province}
            municipality={municipality}
            barangay={barangay}
            onChange={(n, code) => {
              setRegion(n.region);
              setProvince(n.province);
              setMunicipality(n.municipality);
              setBarangay(n.barangay);
              setLocationCode(code);
            }}
          />
        </div>

        <div className="field">
          <label className="label" htmlFor="reg-email">Email address</label>
          <input
            id="reg-email"
            className="input"
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="juan@agri.com"
            autoComplete="email"
          />
        </div>

        <div className="field">
          <label className="label" htmlFor="reg-password">Password (min. 8 characters)</label>
          <input
            id="reg-password"
            className="input"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="••••••••"
            autoComplete="new-password"
          />
        </div>

        <PrivacyCheckbox id="reg-privacy" checked={accepted} onChange={setAccepted} />

        <button className="btn btn-primary" type="submit" disabled={loading}>
          {loading ? <Spinner size={20} /> : 'Create account'}
        </button>

        <div className="link-row">
          Already registered?{' '}
          <span className="link-accent" onClick={() => navigate('/login')}>
            Sign in
          </span>
        </div>
      </form>

      <div className="auth-footer">AgriConnect · Department of Agriculture Partnership</div>
    </div>
  );
};
