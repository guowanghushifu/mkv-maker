import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { BDInfoPage } from '../features/bdinfo/BDInfoPage';

const source = {
  id: 'disc-1',
  name: 'The Amateur 2025',
  path: '/bd_input/The Amateur 2025/BDMV',
  type: 'bdmv' as const,
  size: 1,
  modifiedAt: '2026-03-31T12:00:00Z',
};

describe('BDInfoPage', () => {
  it('renders clean single-pane BDInfo editor with collapsible sample', () => {
    render(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText=""
        parsed={null}
        error={null}
        loading={false}
        onBack={vi.fn()}
        onTextChange={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByRole('heading', { name: /^bdinfo$/i })).toBeInTheDocument();
    const textarea = screen.getByPlaceholderText(/paste full bdinfo text/i);
    expect(textarea).toBeInTheDocument();
    expect(textarea).toHaveClass('p-2.5', 'sm:p-3.5', 'rounded-md');
    expect(textarea.parentElement?.parentElement).toHaveClass('p-2', 'sm:p-5', 'rounded-lg');
    expect(screen.getByText(/bdinfo example/i)).toBeInTheDocument();
    expect(screen.getByText(/disc title:\s+the amateur 2025/i)).toBeInTheDocument();
  });

  it('updates and clears textarea content through onTextChange', () => {
    const onTextChange = vi.fn();
    const { rerender } = render(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText=""
        parsed={null}
        error={null}
        loading={false}
        onBack={vi.fn()}
        onTextChange={onTextChange}
        onSubmit={vi.fn()}
      />
    );

    fireEvent.change(screen.getByPlaceholderText(/paste full bdinfo text/i), {
      target: { value: 'PLAYLIST REPORT' },
    });
    expect(onTextChange).toHaveBeenCalledWith('PLAYLIST REPORT');

    rerender(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText="PLAYLIST REPORT"
        parsed={null}
        error={null}
        loading={false}
        onBack={vi.fn()}
        onTextChange={onTextChange}
        onSubmit={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /clear/i }));
    expect(onTextChange).toHaveBeenLastCalledWith('');
  });

  it('preserves submit gating, loading hint, error alert, and action callbacks', () => {
    const onBack = vi.fn();
    const onSubmit = vi.fn();
    const { rerender } = render(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText=""
        parsed={null}
        error={null}
        loading={false}
        onBack={onBack}
        onTextChange={vi.fn()}
        onSubmit={onSubmit}
      />
    );

    expect(screen.getByRole('button', { name: /continue/i })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: /back/i }));
    expect(onBack).toHaveBeenCalledTimes(1);

    rerender(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText="PLAYLIST REPORT"
        parsed={null}
        error={null}
        loading={true}
        onBack={onBack}
        onTextChange={vi.fn()}
        onSubmit={onSubmit}
      />
    );

    expect(screen.getByRole('button', { name: /parsing/i })).toBeDisabled();
    expect(screen.getByText(/10–60 seconds/i)).toBeInTheDocument();

    rerender(
      <BDInfoPage
        locale="en"
        source={source}
        bdinfoText="PLAYLIST REPORT"
        parsed={null}
        error="Invalid BDInfo"
        loading={false}
        onBack={onBack}
        onTextChange={vi.fn()}
        onSubmit={onSubmit}
      />
    );

    expect(screen.getByRole('alert')).toHaveTextContent('Invalid BDInfo');
    const enabledSubmitButton = screen.getByRole('button', { name: /continue/i });
    expect(enabledSubmitButton).not.toBeDisabled();
    fireEvent.click(enabledSubmitButton);
    expect(onSubmit).toHaveBeenCalledTimes(1);
  });
});
