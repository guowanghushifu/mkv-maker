import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { Layout } from '../components/Layout';

describe('Layout', () => {
  it('renders top navigation bar, workflow steps, and main content', () => {
    render(
      <Layout
        currentStep="scan"
        locale="en"
        onToggleLocale={vi.fn()}
        context={{
          source: 'Waiting',
          playlist: 'Waiting',
          output: 'Waiting',
          task: 'Ready',
        }}
      >
        <div>scan body</div>
      </Layout>
    );

    expect(screen.getByText('MKV Remux')).toBeInTheDocument();
    expect(screen.getByRole('navigation', { name: /workflow steps/i })).toBeInTheDocument();
    expect(screen.getByText('scan body')).toBeInTheDocument();
    // Context strip stays hidden when there are only placeholder values
    expect(screen.queryByRole('region', { name: /current session/i })).toBeNull();
    expect(screen.queryByText('Waiting')).toBeNull();
  });

  it('shows the slim context strip only when real session values are present', () => {
    render(
      <Layout
        currentStep="review"
        locale="zh"
        onToggleLocale={vi.fn()}
        context={{
          source: '夜行者.Nightcrawler.2014.2160p',
          playlist: '00800.MPLS',
          output: '夜行者.Nightcrawler.2014.2160p.mkv',
          task: '进行中',
        }}
      >
        <div>review content</div>
      </Layout>
    );

    const contextStrip = screen.getByRole('region', { name: /当前会话/i });
    expect(contextStrip).toHaveTextContent('夜行者.Nightcrawler.2014.2160p');
    expect(contextStrip).toHaveTextContent('00800.MPLS');
    expect(contextStrip).toHaveTextContent('夜行者.Nightcrawler.2014.2160p.mkv');
    expect(contextStrip).toHaveTextContent('进行中');
  });

  it('marks the active step with aria-current="step"', () => {
    const { container } = render(
      <Layout
        currentStep="editor"
        locale="en"
        onToggleLocale={vi.fn()}
        context={{
          source: 'Nightcrawler Disc',
          playlist: '00800.MPLS',
          output: 'Nightcrawler.mkv',
          task: 'Ready',
        }}
      >
        <div>editor body</div>
      </Layout>
    );

    const activeStepMarkers = container.querySelectorAll('[aria-current="step"]');
    expect(activeStepMarkers.length).toBeGreaterThanOrEqual(1);
    expect(activeStepMarkers[0]).toHaveTextContent('Tracks');
  });

  it('renders the injected build time and fallback in the footer', () => {
    vi.stubEnv('VITE_BUILD_TIME', '2026.04.02 18:30');

    const { rerender } = render(
      <Layout
        currentStep="scan"
        locale="zh"
        onToggleLocale={vi.fn()}
        context={{
          source: 'Nightcrawler Disc',
          playlist: '00800.MPLS',
          output: 'Nightcrawler - 2160p.mkv',
          task: '就绪',
        }}
      >
        <div>scan body</div>
      </Layout>
    );

    expect(screen.getByText(/构建时间:\s*2026\.04\.02 18:30/)).toBeInTheDocument();

    vi.unstubAllEnvs();
    rerender(
      <Layout
        currentStep="scan"
        locale="zh"
        onToggleLocale={vi.fn()}
        context={{
          source: 'Nightcrawler Disc',
          playlist: '00800.MPLS',
          output: 'Nightcrawler - 2160p.mkv',
          task: '就绪',
        }}
      >
        <div>scan body</div>
      </Layout>
    );

    expect(screen.getByText(/构建时间:\s*未注入/)).toBeInTheDocument();
  });

  it('shows Back to Scan only on bdinfo, editor, and review steps', () => {
    const onBackToScan = vi.fn();
    const context = {
      source: 'Nightcrawler Disc',
      playlist: '00800.MPLS',
      output: 'Nightcrawler - 2160p.mkv',
      task: 'Ready',
    };
    const { rerender } = render(
      <Layout currentStep="scan" locale="en" onToggleLocale={vi.fn()} onBackToScan={onBackToScan} context={context}>
        <div>scan body</div>
      </Layout>
    );

    expect(screen.queryByRole('button', { name: /back to scan/i })).toBeNull();

    rerender(
      <Layout currentStep="bdinfo" locale="en" onToggleLocale={vi.fn()} onBackToScan={onBackToScan} context={context}>
        <div>bdinfo body</div>
      </Layout>
    );
    expect(screen.getByRole('button', { name: /back to scan/i })).toBeInTheDocument();

    rerender(
      <Layout currentStep="editor" locale="en" onToggleLocale={vi.fn()} onBackToScan={onBackToScan} context={context}>
        <div>editor body</div>
      </Layout>
    );
    expect(screen.getByRole('button', { name: /back to scan/i })).toBeInTheDocument();

    rerender(
      <Layout currentStep="review" locale="en" onToggleLocale={vi.fn()} onBackToScan={onBackToScan} context={context}>
        <div>review body</div>
      </Layout>
    );
    expect(screen.getByRole('button', { name: /back to scan/i })).toBeInTheDocument();
  });

  it('renders a jump-to-active-job button when showViewActiveJob is enabled', () => {
    const onViewActiveJob = vi.fn();
    render(
      <Layout
        currentStep="scan"
        locale="en"
        onToggleLocale={vi.fn()}
        showViewActiveJob={true}
        onViewActiveJob={onViewActiveJob}
        context={{
          source: 'Disc',
          playlist: '00800.MPLS',
          output: 'Disc.mkv',
          task: 'Running',
        }}
      >
        <div>scan body</div>
      </Layout>
    );

    const viewBtn = screen.getByRole('button', { name: /view active job/i });
    viewBtn.click();
    expect(onViewActiveJob).toHaveBeenCalledTimes(1);
  });

  it('renders the theme toggle button when onToggleTheme is provided and updates its label with theme', () => {
    const onToggleTheme = vi.fn();
    const context = {
      source: 'Waiting',
      playlist: 'Waiting',
      output: 'Waiting',
      task: 'Ready',
    };

    const { rerender } = render(
      <Layout
        currentStep="scan"
        locale="en"
        onToggleLocale={vi.fn()}
        theme="light"
        onToggleTheme={onToggleTheme}
        context={context}
      >
        <div>scan body</div>
      </Layout>
    );

    const toggleToDark = screen.getByRole('button', { name: /switch to dark theme/i });
    toggleToDark.click();
    expect(onToggleTheme).toHaveBeenCalledTimes(1);

    rerender(
      <Layout
        currentStep="scan"
        locale="en"
        onToggleLocale={vi.fn()}
        theme="dark"
        onToggleTheme={onToggleTheme}
        context={context}
      >
        <div>scan body</div>
      </Layout>
    );

    expect(screen.getByRole('button', { name: /switch to light theme/i })).toBeInTheDocument();
  });
});
