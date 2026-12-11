import { Languages, Loader2 } from 'lucide-react';
import { Button } from './components/Button';
import { Layout } from './components/Layout';
import { LoginPage } from './features/auth/LoginPage';
import { BDInfoPage } from './features/bdinfo/BDInfoPage';
import { TrackEditorPage } from './features/draft/TrackEditorPage';
import { ReviewPage } from './features/review/ReviewPage';
import { ScanPage } from './features/sources/ScanPage';
import { useRemuxWorkflow } from './useRemuxWorkflow';

function App() {
  const workflow = useRemuxWorkflow();

  if (workflow.authStatus === 'checking') {
    return (
      <div className="min-h-dvh bg-zinc-50 grid place-items-center" aria-busy="true">
        <Loader2 className="h-5 w-5 animate-spin text-zinc-400" aria-hidden="true" />
      </div>
    );
  }

  if (workflow.currentStep === 'login') {
    return (
      <div className="min-h-dvh bg-zinc-50 flex flex-col pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]">
        <div className="w-full max-w-6xl mx-auto px-2.5 sm:px-6 h-14 flex items-center justify-end">
          <Button variant="ghost" size="sm" onClick={workflow.toggleLocale}>
            <Languages className="h-3.5 w-3.5" aria-hidden="true" />
            <span>{workflow.locale === 'zh' ? '中文 / EN' : 'EN / 中文'}</span>
          </Button>
        </div>
        <LoginPage locale={workflow.locale} onSuccess={workflow.handleLogin} error={workflow.loginError} />
      </div>
    );
  }

  return (
    <Layout
      currentStep={workflow.currentStep}
      locale={workflow.locale}
      onToggleLocale={workflow.toggleLocale}
      onBackToScan={workflow.handleStartNextRemux}
      backToScanDisabled={workflow.currentJob?.status === 'running'}
      showViewActiveJob={workflow.currentJob?.status === 'running' && workflow.currentStep !== 'review'}
      onViewActiveJob={workflow.openActiveJob}
      context={workflow.layoutContext}
    >
      {workflow.step === 'scan' ? (
        <ScanPage
          locale={workflow.locale}
          loading={workflow.scanning}
          error={workflow.scanError}
          sources={workflow.sources}
          selectedSourceId={workflow.selectedSourceId}
          onScan={workflow.handleScan}
          onSelectSource={workflow.handleSourceSelect}
          onNext={() => workflow.goToStep('bdinfo')}
        />
      ) : null}

      {workflow.step === 'bdinfo' && workflow.selectedSource ? (
        <BDInfoPage
          locale={workflow.locale}
          source={workflow.selectedSource}
          bdinfoText={workflow.bdinfoText}
          parsed={workflow.parsedBDInfo}
          error={workflow.bdinfoError}
          loading={workflow.parsingBDInfo}
          onBack={() => workflow.goToStep('scan')}
          onTextChange={workflow.setBdinfoText}
          onSubmit={workflow.handleParseBDInfo}
        />
      ) : null}

      {workflow.step === 'editor' && workflow.draft ? (
        <TrackEditorPage
          locale={workflow.locale}
          draft={workflow.draft}
          warnings={workflow.resolveWarnings}
          filenamePreview={workflow.filenamePreview}
          outputFilename={workflow.outputFilename}
          filenameEdited={workflow.filenameEdited}
          onFilenameChange={workflow.updateOutputFilename}
          onResetFilename={workflow.resetOutputFilename}
          onChange={workflow.updateDraft}
          onBack={() => workflow.goToStep('bdinfo')}
          onNext={() => workflow.goToStep('review')}
        />
      ) : null}

      {workflow.step === 'review' &&
      ((workflow.selectedSource && workflow.parsedBDInfo && workflow.draft) || workflow.currentJob) ? (
        <ReviewPage
          locale={workflow.locale}
          source={workflow.selectedSource}
          bdinfo={workflow.parsedBDInfo}
          draft={workflow.draft}
          outputFilename={workflow.outputFilename || workflow.filenamePreview}
          outputPath={workflow.outputPath}
          submitting={workflow.submittingJob}
          stoppingJob={workflow.stoppingJob}
          startDisabled={workflow.currentJob?.status === 'running'}
          submitError={workflow.submitError}
          overwriteConflictPath={workflow.overwriteConflictPath}
          currentJob={workflow.currentJob}
          currentLog={workflow.currentJobLog}
          onBack={() => workflow.goToStep('editor')}
          onStartNextRemux={workflow.handleStartNextRemux}
          onStopCurrentJob={workflow.handleStopCurrentJob}
          onSubmit={workflow.handleSubmitJob}
          onConfirmOverwrite={() => workflow.handleSubmitJob({ overwrite: true })}
          onCancelOverwrite={workflow.clearOverwriteConflict}
        />
      ) : null}
    </Layout>
  );
}

export default App;
