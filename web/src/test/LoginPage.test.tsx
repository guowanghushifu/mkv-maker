import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { messages } from '../i18n';
import { LoginPage } from '../features/auth/LoginPage';

describe('LoginPage', () => {
  it('removes unnecessary login subtitle from both locale message sets', () => {
    expect('subtitle' in messages.zh.login).toBe(false);
    expect('subtitle' in messages.en.login).toBe(false);
  });

  it('renders the standalone login card outside the workflow header shell', () => {
    render(<LoginPage locale="en" onSuccess={vi.fn()} />);

    expect(screen.queryByRole('navigation')).toBeNull();
    expect(screen.getByRole('heading', { name: /login/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /continue/i })).toBeInTheDocument();
  });

  it('requires a password before submitting', () => {
    const onSuccess = vi.fn();
    render(<LoginPage locale="en" onSuccess={onSuccess} />);

    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    expect(onSuccess).not.toHaveBeenCalled();
    expect(screen.getByText(/password is required/i)).toBeInTheDocument();
  });

  it('submits a trimmed password and supports visibility toggle', () => {
    const onSuccess = vi.fn();
    render(<LoginPage locale="en" onSuccess={onSuccess} />);

    const passwordInput = screen.getByLabelText(/^password$/i) as HTMLInputElement;
    expect(passwordInput.type).toBe('password');

    fireEvent.click(screen.getByRole('button', { name: /show password/i }));
    expect(passwordInput.type).toBe('text');

    fireEvent.click(screen.getByRole('button', { name: /hide password/i }));
    expect(passwordInput.type).toBe('password');

    fireEvent.change(passwordInput, {
      target: { value: '  my-secret  ' },
    });
    fireEvent.click(screen.getByRole('button', { name: /continue/i }));

    expect(onSuccess).toHaveBeenCalledWith('my-secret');
  });
});
