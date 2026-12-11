import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Draft, ParsedBDInfo, SourceEntry } from '../api/types';
import { ReviewPage } from '../features/review/ReviewPage';

const baseSource: SourceEntry = {
  id: 'disc-1',
  name: 'Nightcrawler Disc',
  path: '/bd_input/Nightcrawler/BDMV',
  type: 'bdmv',
  size: 1,
  modifiedAt: '2026-03-30T00:00:00Z',
};

const baseBdinfo: ParsedBDInfo = {
  playlistName: '00003.MPLS',
  rawText: 'PLAYLIST REPORT',
  audioLabels: [],
  subtitleLabels: [],
};

const baseDraft: Draft = {
  title: 'Nightcrawler',
  outputDir: '/remux',
  dvMergeEnabled: true,
  video: { name: 'Main Video', codec: 'HEVC', resolution: '2160p', hdrType: 'DV.HDR' },
  audio: [],
  subtitles: [],
};

describe('ReviewPage', () => {
  it('renders output tracks, progress percentage, progress bar, command preview, and log', () => {
    render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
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
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByRole('heading', { name: /review & remux/i })).toBeInTheDocument();
    expect(screen.getByText(/output tracks/i)).toBeInTheDocument();
    expect(screen.getByText(/current task/i)).toBeInTheDocument();
    expect(screen.getByText('42%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '42');
    expect(screen.getByText(/mkvmerge/i).closest('pre')).not.toBeNull();
    expect(screen.getByText(/--output/i)).toBeInTheDocument();
    expect(screen.getByText(/\[2026-03-30T00:00:01Z\] Progress: 42%/i).closest('pre')).not.toBeNull();
    expect(screen.getByText('/remux/Nightcrawler - 2160p.mkv')).toBeInTheDocument();
  });

  it('shows 0 percent progress when current job has no progressPercent yet', () => {
    render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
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
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByText('0%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '0');
  });

  it('disables start while a remux is currently running', () => {
    render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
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
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: /start remux/i })).toBeDisabled();
    expect(screen.getByText(/already running/i)).toBeInTheDocument();
  });

  it('places emergency stop immediately after start remux and matches running/submitting/stopping states', () => {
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
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: /emergency stop/i })).toBeDisabled();

    rerender(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    const startButton = screen.getByRole('button', { name: /start remux/i });
    const stopButton = screen.getByRole('button', { name: /emergency stop/i });
    expect(stopButton).toBeEnabled();
    expect(startButton.compareDocumentPosition(stopButton)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);

    rerender(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={true}
        stoppingJob={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );
    expect(screen.getByRole('button', { name: /emergency stop/i })).toBeDisabled();

    rerender(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        stoppingJob={true}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );
    expect(screen.getByRole('button', { name: /stopping/i })).toBeDisabled();
  });

  it('renders selected audio and subtitle tracks with default and forced badges', () => {
    const draft: Draft = {
      ...baseDraft,
      audio: [
        { id: 'A1', sourceIndex: 0, name: 'English Atmos', language: 'eng', selected: true, default: true },
        { id: 'A2', sourceIndex: 1, name: 'Unused Audio', language: 'fra', selected: false, default: false },
      ],
      subtitles: [
        {
          id: 'S1',
          sourceIndex: 0,
          name: 'English PGS',
          language: 'eng',
          selected: true,
          default: false,
          forced: true,
        },
      ],
    };

    render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={draft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(screen.getByText('Main Video')).toBeInTheDocument();
    expect(screen.getByText('English Atmos')).toBeInTheDocument();
    expect(screen.queryByText('Unused Audio')).not.toBeInTheDocument();
    expect(screen.getByText('English PGS')).toBeInTheDocument();
    expect(screen.getByText('default')).toBeInTheDocument();
    expect(screen.getByText('forced')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /start next remux/i })).toBeEnabled();
    expect(screen.queryByText(/current task/i)).not.toBeInTheDocument();
  });

  it('scrolls the log panel to the latest output when the log changes', () => {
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
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog="[2026-03-29T12:00:00Z] line 1"
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    rerender(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={currentJob}
        currentLog={'[2026-03-29T12:00:00Z] line 1\n[2026-03-29T12:00:01Z] line 2'}
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    expect(scrollTopSetter).toHaveBeenCalledWith(240);
  });

  it('renders overwrite conflict banner and monitor-only mode', () => {
    const onConfirmOverwrite = vi.fn();
    const onCancelOverwrite = vi.fn();

    const { rerender } = render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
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

    expect(screen.getByRole('alert')).toHaveTextContent('Output File Exists');
    fireEvent.click(screen.getByRole('button', { name: /overwrite & start/i }));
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
    expect(screen.getByRole('button', { name: /emergency stop/i })).toBeEnabled();
  });

  it('uses a responsive 2x2 grid on mobile and single flex row on desktop for review actions', () => {
    const { rerender } = render(
      <ReviewPage
        locale="en"
        source={baseSource}
        bdinfo={baseBdinfo}
        draft={baseDraft}
        outputFilename="Nightcrawler - 2160p.mkv"
        outputPath="/remux/Nightcrawler - 2160p.mkv"
        submitting={false}
        startDisabled={false}
        submitError={null}
        currentJob={null}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    const backButton = screen.getByRole('button', { name: /back/i });
    const startButton = screen.getByRole('button', { name: /start remux/i });
    const stopButton = screen.getByRole('button', { name: /emergency stop/i });
    const nextButton = screen.getByRole('button', { name: /start next remux/i });
    const actionBar = startButton.parentElement;

    expect(actionBar).toHaveClass('grid', 'grid-cols-2', 'sm:flex');
    expect(startButton).toHaveClass('order-1', 'sm:order-2', 'w-full', 'sm:w-auto');
    expect(stopButton).toHaveClass('order-2', 'sm:order-3', 'w-full', 'sm:w-auto');
    expect(backButton).toHaveClass('order-3', 'sm:order-1', 'w-full', 'sm:w-auto');
    expect(nextButton).toHaveClass('order-4', 'sm:order-4', 'sm:ml-auto', 'w-full', 'sm:w-auto');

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
        }}
        currentLog=""
        onBack={vi.fn()}
        onStartNextRemux={vi.fn()}
        onStopCurrentJob={vi.fn()}
        onSubmit={vi.fn()}
      />
    );

    const monitorStop = screen.getByRole('button', { name: /emergency stop/i });
    const monitorNext = screen.getByRole('button', { name: /start next remux/i });
    expect(monitorStop.parentElement).toHaveClass('grid', 'grid-cols-2', 'sm:flex');
    expect(monitorNext.parentElement).toBe(monitorStop.parentElement);
  });
});
