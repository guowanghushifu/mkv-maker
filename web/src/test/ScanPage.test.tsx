import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ScanPage } from '../features/sources/ScanPage';

const longPathSource = {
  id: 'disc-1',
  name: '倩女幽魂.A.Chinese.Ghost.Story.AKA.Sien.lui.yau.wan.1987.FRA.UHD.Blu-ray.2160p.DV.HDR.HEVC.DTS-HD.MA.7.1-sh@CHDBits',
  path: '/bd_input/倩女幽魂.A.Chinese.Ghost.Story.AKA.Sien.lui.yau.wan.1987.FRA.UHD.Blu-ray.2160p.DV.HDR.HEVC.DTS-HD.MA.7.1-sh@CHDBits',
  type: 'bdmv' as const,
  size: 1024,
  modifiedAt: '2026-03-29T12:00:00Z',
};

const secondSource = {
  ...longPathSource,
  id: 'disc-2',
  name: 'Another Disc',
  path: '/bd_input/Another Disc/BDMV',
};

const isoSource = {
  ...longPathSource,
  id: 'iso-1',
  name: 'Nightcrawler',
  path: '/bd_input/Nightcrawler.iso',
  type: 'iso' as const,
};

describe('ScanPage', () => {
  it('renders selectable source cards with type badge, size, and title attributes', () => {
    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource, isoSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />
    );

    expect(screen.getByRole('heading', { name: /scan sources/i })).toBeInTheDocument();
    expect(screen.getByText('BDMV')).toBeInTheDocument();
    expect(screen.getByText('ISO')).toBeInTheDocument();
    expect(screen.getAllByText('1.0 KB')).toHaveLength(2);
    expect(screen.getByText(longPathSource.name)).toHaveAttribute('title', longPathSource.name);
    expect(screen.getByText(longPathSource.path)).toHaveAttribute('title', longPathSource.path);
  });

  it('marks the selected source radio input and highlights its card', () => {
    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource]}
        selectedSourceId={longPathSource.id}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />
    );

    const radio = screen.getByRole('radio', { name: new RegExp(longPathSource.name, 'i') });
    expect(radio).toBeChecked();
    expect(radio.closest('label')).toHaveClass('border-blue-600');
  });

  it('keeps continue disabled until a source is selected and forwards selection changes', () => {
    const onSelectSource = vi.fn();
    const onNext = vi.fn();
    const { rerender } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource, secondSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={onSelectSource}
        onNext={onNext}
      />
    );

    const nextButton = screen.getByRole('button', { name: /continue/i });
    expect(nextButton).toBeDisabled();

    fireEvent.click(screen.getByLabelText(new RegExp(secondSource.name, 'i')));
    expect(onSelectSource).toHaveBeenCalledWith(secondSource.id);
    expect(onNext).not.toHaveBeenCalled();

    rerender(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource, secondSource]}
        selectedSourceId={secondSource.id}
        onScan={vi.fn()}
        onSelectSource={onSelectSource}
        onNext={onNext}
      />
    );

    const enabledNextButton = screen.getByRole('button', { name: /continue/i });
    expect(enabledNextButton).not.toBeDisabled();
    fireEvent.click(enabledNextButton);
    expect(onNext).toHaveBeenCalledTimes(1);
  });

  it('shows empty state copy mentioning BDMV and ISO support', () => {
    const { rerender } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />
    );

    expect(screen.getByText(/BDMV folders and ISO files/i)).toBeInTheDocument();

    rerender(
      <ScanPage
        locale="zh"
        loading={false}
        error={null}
        sources={[]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />
    );

    expect(screen.getByText(/BDMV 目录和 ISO 文件/i)).toBeInTheDocument();
  });

  it('filters sources by search query, clears search, and toggles sorting', () => {
    const olderAlpha = {
      id: 'alpha',
      name: 'Alpha Film',
      path: '/bd_input/Alpha',
      type: 'bdmv' as const,
      size: 100,
      modifiedAt: '2026-01-01T00:00:00Z',
    };
    const newerZulu = {
      id: 'zulu',
      name: 'Zulu ISO',
      path: '/bd_input/Zulu.iso',
      type: 'iso' as const,
      size: 200,
      modifiedAt: '2026-03-01T00:00:00Z',
    };

    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[olderAlpha, newerZulu]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />
    );

    const cardTitles = () =>
      screen.getAllByRole('radio').map((radio) => radio.getAttribute('aria-label')?.replace(/^Select /, ''));

    expect(cardTitles()).toEqual(['Zulu ISO', 'Alpha Film']);

    fireEvent.click(screen.getByRole('button', { name: /latest modified/i }));
    expect(cardTitles()).toEqual(['Alpha Film', 'Zulu ISO']);

    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'zulu' } });
    expect(cardTitles()).toEqual(['Zulu ISO']);

    fireEvent.click(screen.getByRole('button', { name: /clear filter/i }));
    expect(cardTitles()).toEqual(['Alpha Film', 'Zulu ISO']);
  });
});
