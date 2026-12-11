import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { Button } from '../components/Button';
import { StatusBadge } from '../components/StatusBadge';

describe('UI primitives', () => {
  it('renders button variants and sizes cleanly', () => {
    render(
      <>
        <Button onClick={vi.fn()}>Primary</Button>
        <Button variant="subtle" size="sm">
          Subtle
        </Button>
        <Button variant="danger">Danger</Button>
        <Button variant="ghost">Ghost</Button>
      </>
    );

    expect(screen.getByRole('button', { name: 'Primary' })).toHaveClass('bg-zinc-900', 'h-9', 'rounded-md');
    expect(screen.getByRole('button', { name: 'Primary' })).not.toHaveClass('rounded-lg');
    expect(screen.getByRole('button', { name: 'Subtle' })).toHaveClass('border-zinc-200', 'h-8', 'rounded-md');
    expect(screen.getByRole('button', { name: 'Danger' })).toHaveClass('bg-red-600', 'rounded-md');
    expect(screen.getByRole('button', { name: 'Ghost' })).toHaveClass('text-zinc-600', 'rounded-md');
  });

  it('renders localized status badges for running, succeeded, and failed jobs', () => {
    const { rerender } = render(<StatusBadge status="running" locale="en" />);
    expect(screen.getByText('Running')).toHaveClass('text-amber-700');

    rerender(<StatusBadge status="succeeded" locale="en" />);
    expect(screen.getByText('Succeeded')).toHaveClass('text-emerald-700');

    rerender(<StatusBadge status="failed" locale="zh" />);
    expect(screen.getByText('失败')).toHaveClass('text-red-700');
  });
});
