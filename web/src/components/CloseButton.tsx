import React from 'react';
import { Icon } from './Icon';

/**
 * The close (X) button of every dialog, sheet and drawer: always a circle. The global touch-target rule gives every button a
 * 52px minimum height, which stretched small round buttons into ovals; this class overrides it and keeps the tap area at 44px or more
 * with an invisible margin instead. Variants: `plain` has no background until hovered (toasts, install prompt, clear-search); `onDark` is for a dark or coloured header; `overlay` for a button over a photo.
 */
export const CloseButton: React.FC<{
  onClick: (e: React.MouseEvent<HTMLButtonElement>) => void;
  label?: string;
  size?: 'xs' | 'sm' | 'md' | 'lg';
  variant?: 'filled' | 'plain' | 'onDark' | 'overlay';
  disabled?: boolean;
  className?: string;
  style?: React.CSSProperties;
}> = ({ onClick, label = 'Close', size = 'md', variant = 'filled', disabled, className = '', style }) => (
  <button
    type="button"
    onClick={onClick}
    disabled={disabled}
    aria-label={label}
    className={`close-circle close-circle--${size}${variant === 'filled' ? '' : ` close-circle--${variant}`} ${className}`.trim()}
    style={style}
  >
    <Icon name="close" size="1em" style={{ margin: 0, verticalAlign: 'middle' }} />
  </button>
);
