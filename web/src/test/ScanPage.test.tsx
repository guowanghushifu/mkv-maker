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
  it('renders scan content inside the workspace card and toolbar layout', () => {
    const { container } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource, secondSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    expect(container.querySelector('.workspace-card.scan-workspace')).not.toBeNull();
    expect(container.querySelector('.workspace-toolbar')).not.toBeNull();
    expect(container.querySelector('.source-grid')).not.toBeNull();
  });

  it('renders sources as selectable cards before the table details', () => {
    const { container } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    expect(container.querySelector('.source-grid')).not.toBeNull();
    expect(container.querySelectorAll('.source-card')).toHaveLength(1);
    expect(screen.getByText(longPathSource.name).closest('.source-card')).not.toBeNull();
    expect(screen.getByText(/BDMV Directory/i)).toBeInTheDocument();
    expect(screen.getByText(/1\.0 KB/i)).toBeInTheDocument();
  });

  it('uses a dedicated two-up grid layout for source cards', () => {
    const { container } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource, secondSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    expect(container.querySelector('.source-grid.source-grid-two-up')).not.toBeNull();
  });

  it('renders long source names with hoverable full text metadata in the source card', () => {
    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    const nameText = screen.getByText(longPathSource.name);
    expect(nameText).toHaveAttribute('title', longPathSource.name);
    expect(nameText).toHaveClass('source-card-title');
  });

  it('renders long source paths with hoverable full text metadata in the source card', () => {
    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    const pathText = screen.getByText(longPathSource.path);
    expect(pathText).toHaveAttribute('title', longPathSource.path);
    expect(pathText).toHaveClass('source-card-path');
  });

  it('marks the selected source card with an active state', () => {
    const { container } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[longPathSource]}
        selectedSourceId={longPathSource.id}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    expect(container.querySelector('.source-card.is-selected')).not.toBeNull();
  });

  it('keeps next disabled until a source is selected and forwards selection changes', () => {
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
      />,
    );

    const nextButton = screen.getByRole('button', { name: /continue to bdinfo/i });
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
      />,
    );

    const enabledNextButton = screen.getByRole('button', { name: /continue to bdinfo/i });
    expect(enabledNextButton).not.toBeDisabled();
    fireEvent.click(enabledNextButton);
    expect(onNext).toHaveBeenCalledTimes(1);
  });

  it('renders the scan and next buttons and shows the ISO badge', () => {
    render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[isoSource]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    expect(Array.from(document.querySelectorAll('.workspace-toolbar button')).map((node) => node.textContent?.trim())).toEqual([
      'Scan Sources',
      'Continue to BDInfo',
    ]);
    expect(document.querySelector('.source-card-badge')?.textContent).toBe('ISO File');
  });

  it('updates the scan copy to mention ISO input support', () => {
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
      />,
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
      />,
    );

    expect(screen.getByText(/BDMV 目录和 ISO 文件/i)).toBeInTheDocument();
  });

  it('filters sources by search query and toggles sorting outside workspace-toolbar', () => {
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

    const { container } = render(
      <ScanPage
        locale="en"
        loading={false}
        error={null}
        sources={[olderAlpha, newerZulu]}
        selectedSourceId={null}
        onScan={vi.fn()}
        onSelectSource={vi.fn()}
        onNext={vi.fn()}
      />,
    );

    const cardTitles = () =>
      Array.from(container.querySelectorAll('.source-card-title')).map((el) => el.textContent?.trim());

    expect(cardTitles()).toEqual(['Zulu ISO', 'Alpha Film']);
    expect(Array.from(document.querySelectorAll('.workspace-toolbar button')).map((n) => n.textContent?.trim())).toEqual([
      'Scan Sources',
      'Continue to BDInfo',
    ]);

    fireEvent.click(screen.getByRole('button', { name: /sort: latest modified/i }));
    expect(cardTitles()).toEqual(['Alpha Film', 'Zulu ISO']);

    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'zulu' } });
    expect(cardTitles()).toEqual(['Zulu ISO']);
  });
});
