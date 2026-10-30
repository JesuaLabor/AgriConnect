import { Icon } from '../Icon';

export const getRoleBadge = (role?: string) => {
  switch (role) {
    case 'farmer':
      return { label: <><Icon name="crop" /> Farmer</>, bg: '#dcfce7', color: '#15803d' };
    case 'supplier':
      return { label: <><Icon name="store" /> Supplier</>, bg: '#e0f2fe', color: '#0369a1' };
    case 'lgu':
    case 'tenant_admin':
    case 'lgu_staff':
    case 'lgu_officer':
      return { label: <><Icon name="government" /> LGU Staff</>, bg: '#fef3c7', color: '#b45309' };
    case 'buyer':
      return { label: <><Icon name="cart" /> Buyer</>, bg: '#f1f5f9', color: '#475569' };
    default:
      return { label: <><Icon name="user" /> Member</>, bg: '#f1f5f9', color: '#475569' };
  }
};

export const getCategoryLabel = (cat: string) => {
  switch (cat) {
    case 'crop_advice':
      return <><Icon name="seedling" /> Crop Care</>;
    case 'pest_control':
      return <><Icon name="bug" /> Pest Control</>;
    case 'market_talk':
      return <><Icon name="money" /> Market & Prices</>;
    case 'equipment':
      return <><Icon name="tractor" /> Equipment</>;
    case 'general':
    default:
      return <><Icon name="crop" /> General Farming</>;
  }
};

export const formatTimeAgo = (dateStr: string) => {
  try {
    const diff = Math.floor((Date.now() - new Date(dateStr).getTime()) / 1000);
    if (diff < 60) return 'Just now';
    if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
    if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
    if (diff < 604800) return `${Math.floor(diff / 86400)}d ago`;
    return new Date(dateStr).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
  } catch {
    return dateStr;
  }
};
