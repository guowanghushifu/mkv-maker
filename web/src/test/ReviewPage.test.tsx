import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Draft, ParsedBDInfo, SourceEntry } from '../api/types';
import { ReviewPage } from '../features/review/ReviewPage';

describe('ReviewPage', () => {
  it('renders review actions, summary, and job console inside light workspace cards', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-30T00:00:00Z',
    } satisfies SourceEntry;
    const bdinfo: ParsedBDInfo = { playlistName: '00003.MPLS', rawText: 'PLAYLIST REPORT', audioLabels: [], subtitleLabels: [] };
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;
    const currentJob = {
      id: 'job-123',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00003.MPLS',
      createdAt: '2026-03-30T00:00:00Z',
      status: 'running' as const,
      progressPercent: 42,
    };

    const { container } = render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(container.querySelector('.workspace-card.review-workspace')).not.toBeNull();
    expect(container.querySelector('.review-track-panel.review-section-card')).not.toBeNull();
    expect(container.querySelector('.review-actions.review-section-card')).not.toBeNull();
    expect(container.querySelector('.job-console.review-section-card')).not.toBeNull();
    expect(screen.queryByText('/remux/Nightcrawler - 2160p.mkv', { selector: '.review-track-panel .muted-text' })).toBeNull();
  });

  it('renders progress percentage, progress bar, and formatted command preview', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-30T00:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00003.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={{
          id: 'job-123',
          sourceName: 'Nightcrawler Disc',
          outputName: 'Nightcrawler - 2160p.mkv',
          outputPath: '/remux/Nightcrawler - 2160p.mkv',
          playlistName: '00003.MPLS',
          createdAt: '2026-03-30T00:00:00Z',
          status: 'running',
          progressPercent: 42,
          commandPreview: 'mkvmerge\n  --output\n  /remux/Nightcrawler - 2160p.mkv',
        }}
        currentLog="[2026-03-30T00:00:01Z] Progress: 42%"
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByText('42%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '42');
    expect(screen.getByText(/mkvmerge/i)).toBeInTheDocument();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
    expect(screen.getByText(/mkvmerge/i).closest('pre')).toHaveClass('scroll-panel');
    expect(screen.getByText(/\[2026-03-30T00:00:01Z\] Progress: 42%/i)).toHaveClass('scroll-panel');
    expect(screen.getByRole('button', { name: /start next remux/i }).closest('.review-actions-secondary')).not.toBeNull();
    const currentRemuxPanel = screen.getByText(/current remux/i).closest('.job-console') as HTMLElement | null;
    expect(currentRemuxPanel).not.toBeNull();
    expect(within(currentRemuxPanel!).queryByText(/^Nightcrawler Disc$/i)).toBeNull();
    expect(within(currentRemuxPanel!).queryByText(/^00003\.MPLS$/i)).toBeNull();
    expect(screen.queryByText(/^Output$/i)).toBeNull();
    expect(currentRemuxPanel?.querySelector('.review-summary-card.review-summary-card-full')).not.toBeNull();
  });

  it('renders the current remux panel when a task is present', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={{
          id: 'job-123',
          sourceName: 'Nightcrawler Disc',
          outputName: 'Nightcrawler - 2160p.mkv',
          outputPath: '/remux/Nightcrawler - 2160p.mkv',
          playlistName: '00800.MPLS',
          createdAt: '2026-03-29T12:00:00Z',
          status: 'running',
        }}
        currentLog="[2026-03-29T12:00:00Z] remux started"
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByText(/current remux/i)).toBeInTheDocument();
    expect(screen.getByText(/running/i)).toBeInTheDocument();
    expect(screen.getByText(/remux started/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /back/i }).compareDocumentPosition(screen.getByText(/current remux/i))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING
    );
  });

  it('shows 0 percent progress when current job has no progressPercent yet', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={{
          id: 'job-123',
          sourceName: 'Nightcrawler Disc',
          outputName: 'Nightcrawler - 2160p.mkv',
          outputPath: '/remux/Nightcrawler - 2160p.mkv',
          playlistName: '00800.MPLS',
          createdAt: '2026-03-29T12:00:00Z',
          status: 'running',
        }}
        currentLog="[2026-03-29T12:00:00Z] remux started"
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByText('0%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '0');
  });

  it('disables start while a remux is currently running', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled
        submitError="A remux is already running. Please wait for it to finish."
        currentJob={{
          id: 'job-123',
          sourceName: 'Nightcrawler Disc',
          outputName: 'Nightcrawler - 2160p.mkv',
          outputPath: '/remux/Nightcrawler - 2160p.mkv',
          playlistName: '00800.MPLS',
          createdAt: '2026-03-29T12:00:00Z',
          status: 'running',
        }}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByRole('button', { name: /start remux/i })).toBeDisabled();
    expect(screen.getByText(/already running/i)).toBeInTheDocument();
  });

  it('renders an emergency stop button next to start remux and disables it without a running task', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onStopCurrentJob={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByRole('button', { name: /emergency stop remux/i })).toBeDisabled();
  });

  it('keeps the emergency stop button in the primary action row and matches running, submitting, and stopping states', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;
    const currentJob = {
      id: 'job-123',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-04-02T00:00:00Z',
      status: 'running' as const,
    };

    const { rerender } = render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onStopCurrentJob={() => {}}
        onSubmit={() => {}}
      />
    );

    const stopButton = screen.getByRole('button', { name: /emergency stop remux/i });
    expect(stopButton).toBeEnabled();
    expect(stopButton.closest('.review-actions-primary')).not.toBeNull();
    expect(stopButton.closest('.review-actions-secondary')).toBeNull();

    rerender(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={true}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onStopCurrentJob={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByRole('button', { name: /emergency stop remux/i })).toBeDisabled();

    rerender(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={true}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onStopCurrentJob={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByRole('button', { name: /stopping remux/i })).toBeDisabled();
  });

  it('still shows start next remux when no current task snapshot is available', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByRole('button', { name: /start next remux/i })).toBeEnabled();
    expect(screen.queryByText(/current remux/i)).not.toBeInTheDocument();
  });

  it('renders the final track list inside a dedicated review panel', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [{ id: 'A1', sourceIndex: 0, name: 'English Atmos', language: 'eng', selected: true, default: true }],
      subtitles: [{ id: 'S1', sourceIndex: 0, name: 'English PGS', language: 'eng', selected: true, default: false }],
    } satisfies Draft;

    render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(screen.getByText(/final track list/i).closest('.review-track-panel')).not.toBeNull();
    expect(screen.getByText(/english atmos/i)).toBeInTheDocument();
    expect(screen.getByText(/english pgs/i)).toBeInTheDocument();
  });

  it('scrolls the log panel to the latest output when the log changes', () => {
    const source = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    } satisfies SourceEntry;
    const bdinfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    } satisfies ParsedBDInfo;
    const draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    } satisfies Draft;
    const currentJob = {
      id: 'job-123',
      sourceName: 'Nightcrawler Disc',
      outputName: 'Nightcrawler - 2160p.mkv',
      outputPath: '/remux/Nightcrawler - 2160p.mkv',
      playlistName: '00800.MPLS',
      createdAt: '2026-03-29T12:00:00Z',
      status: 'running' as const,
    };

    const scrollTopSetter = vi.fn();
    Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
      configurable: true,
      get: () => 240,
    });
    Object.defineProperty(HTMLElement.prototype, 'scrollTop', {
      configurable: true,
      get: () => 0,
      set: scrollTopSetter,
    });

    const { rerender } = render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog="[2026-03-29T12:00:00Z] line 1"
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    rerender(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog={'[2026-03-29T12:00:00Z] line 1\n[2026-03-29T12:00:01Z] line 2'}
        onBack={() => {}}
        onStartNextRemux={() => {}}
        onSubmit={() => {}}
      />
    );

    expect(scrollTopSetter).toHaveBeenCalledWith(240);
  });

  it('renders pre-remux confirmation summary, overwrite conflict banner, and monitor-only mode', () => {
    const onConfirmOverwrite = vi.fn();
    const onCancelOverwrite = vi.fn();
    const source: SourceEntry = {
      id: 'disc-1',
      name: 'Nightcrawler Disc',
      path: '/bd_input/Nightcrawler/BDMV',
      type: 'bdmv',
      size: 1,
      modifiedAt: '2026-03-29T12:00:00Z',
    };
    const bdinfo: ParsedBDInfo = {
      playlistName: '00800.MPLS',
      rawText: 'PLAYLIST REPORT',
      audioLabels: [],
      subtitleLabels: [],
    };
    const draft: Draft = {
      title: 'Nightcrawler',
      outputDir: '/remux',
      dvMergeEnabled: true,
      video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
      audio: [],
      subtitles: [],
    };

    const { rerender, container } = render(
      <ReviewPage
        locale="en"
        source={source}
        bdinfo={bdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        overwriteConflictPath="/remux/Nightcrawler - 2160p.mkv"
        currentJob={null}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
        onConfirmOverwrite={onConfirmOverwrite}
        onCancelOverwrite={onCancelOverwrite}
      />
    );

    expect(container.querySelector('.review-summary-grid.review-section-card')).toHaveTextContent(
      '/remux/Nightcrawler - 2160p.mkv'
    );
    expect(screen.getByRole('alert')).toHaveTextContent('Output File Already Exists');
    fireEvent.click(screen.getByRole('button', { name: /overwrite & start remux/i }));
    expect(onConfirmOverwrite).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: /cancel/i }));
    expect(onCancelOverwrite).toHaveBeenCalledTimes(1);

    rerender(
      <ReviewPage
        locale="en"
        source={null}
        bdinfo={null}
        draft={null}
        submitting={false}
        startDisabled={true}
        submitError={null}
        currentJob={{
          id: 'job-bg',
          sourceName: 'Background Disc',
          outputName: 'Background.mkv',
          outputPath: '/remux/Background.mkv',
          playlistName: '00001.MPLS',
          createdAt: '2026-03-29T12:00:00Z',
          status: 'running',
          progressPercent: 18,
        }}
        currentLog="running"
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByText(/monitoring active background remux task/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /start remux/i })).toBeNull();
    expect(screen.getByRole('button', { name: /emergency stop remux/i })).toBeEnabled();
  });
});
