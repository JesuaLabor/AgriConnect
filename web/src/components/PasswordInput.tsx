import React, { useState } from 'react';
import { Icon } from './Icon';

type Props = Omit<React.InputHTMLAttributes<HTMLInputElement>, 'type'>;

/**
 * A password field with a button that shows or hides what was typed (a 12-character password is easy to mistype on a phone).
 * It takes the props of a normal input; the button is part of the field, labelled, and works with the keyboard.
 */
export const PasswordInput: React.FC<Props> = ({ className, style, ...rest }) => {
  const [shown, setShown] = useState(false);
  return (
    <div style={{ position: 'relative' }}>
      <input {...rest} type={shown ? 'text' : 'password'} className={className} style={{ ...style, paddingRight: 52 }} />
      <button
        type="button"
        onClick={() => setShown((s) => !s)}
        aria-label={shown ? 'Hide password' : 'Show password'}
        aria-pressed={shown}
        style={{
          position: 'absolute', right: 4, top: '50%', transform: 'translateY(-50%)', width: 44, height: 44,
          display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'none', border: 'none', cursor: 'pointer',
          color: 'var(--color-text-light, #6B7280)', fontSize: 18, padding: 0,
        }}
      >
        <Icon name={shown ? 'hide' : 'view'} />
      </button>
    </div>
  );
};
