import { useEffect, useRef, useState } from 'react';
import { ApiError, UnauthorizedError, createApiClient } from './api/client';
import type { CurrentJobSnapshot, Draft, Job, ParsedBDInfo, ResolveWarning, SourceEntry } from './api/types';
import type { WorkflowStep } from './components/Layout';
import { buildFilenamePreview, validateOutputFilename } from './features/draft/filename';
import { formatVideoSourceAttributes } from './features/draft/videoAttributes';
import {
  getMessages,
  loadStoredLocale,
  saveStoredLocale,
  type Locale,
} from './i18n';
import {
  playRemuxCompletionChime,
  prepareRemuxCompletionAlerts,
  showRemuxCompletionNotification,
} from './remuxCompletionAlert';
import {
  loadStoredWorkflowState,
  saveStoredWorkflowState,
  type PersistedWorkflowState,
} from './workflowState';

export type AuthStatus = 'checking' | 'authenticated' | 'unauthenticated';

const api = createApiClient();

function normalizeDraft(nextDraft: Draft, fallbackOutputDir = '/remux'): Draft {
  return {
    ...nextDraft,
    outputDir: nextDraft.outputDir || fallbackOutputDir || '/remux',
    dvMergeEnabled:
      typeof nextDraft.dvMergeEnabled === 'boolean'
        ? nextDraft.dvMergeEnabled
        : (nextDraft.video.hdrType || '').toUpperCase().includes('DV'),
  };
}

export function useRemuxWorkflow() {
  const [initialWorkflow] = useState(() => loadStoredWorkflowState());
  const [locale, setLocale] = useState<Locale>(() => loadStoredLocale());
  const [authStatus, setAuthStatus] = useState<AuthStatus>('checking');
  const authStatusRef = useRef<AuthStatus>('checking');
  const [sessionOutputDir, setSessionOutputDir] = useState('/remux');
  const [step, setStep] = useState<WorkflowStep>(() =>
    initialWorkflow?.step && initialWorkflow.step !== 'login' ? initialWorkflow.step : 'scan'
  );
  const [sources, setSources] = useState<SourceEntry[]>(() => initialWorkflow?.sources ?? []);
  const [selectedSourceId, setSelectedSourceId] = useState<string | null>(() => initialWorkflow?.selectedSourceId ?? null);
  const [scanning, setScanning] = useState(false);
  const [bdinfoText, setBdinfoText] = useState(() => initialWorkflow?.bdinfoText ?? '');
  const [parsedBDInfo, setParsedBDInfo] = useState<ParsedBDInfo | null>(() => initialWorkflow?.parsedBDInfo ?? null);
  const [resolveWarnings, setResolveWarnings] = useState<ResolveWarning[]>(() => initialWorkflow?.resolveWarnings ?? []);
  const [bdinfoError, setBdinfoError] = useState<string | null>(null);
  const [scanError, setScanError] = useState<string | null>(null);
  const [loginError, setLoginError] = useState<string | null>(null);
  const [parsingBDInfo, setParsingBDInfo] = useState(false);
  const [draft, setDraft] = useState<Draft | null>(() => initialWorkflow?.draft ?? null);
  const [outputFilename, setOutputFilename] = useState(() => initialWorkflow?.outputFilename ?? '');
  const [filenameEdited, setFilenameEdited] = useState(() => initialWorkflow?.filenameEdited ?? false);
  const [submittingJob, setSubmittingJob] = useState(false);
  const [stoppingJob, setStoppingJob] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [overwriteConflictPath, setOverwriteConflictPath] = useState<string | null>(null);
  const [currentJob, setCurrentJob] = useState<Job | null>(null);
  const [currentJobLog, setCurrentJobLog] = useState('');
  const [currentWorkflowJobId, setCurrentWorkflowJobId] = useState<string | null>(
    () => initialWorkflow?.currentJobId ?? null
  );
  const currentWorkflowJobIdRef = useRef<string | null>(currentWorkflowJobId);

  const text = getMessages(locale);
  const latestMessagesRef = useRef(text);
  latestMessagesRef.current = text;
  const selectedSource = sources.find((source) => source.id === selectedSourceId) ?? null;
  const currentStep: WorkflowStep = authStatus === 'authenticated' ? step : 'login';
  const fallbackTitle = draft?.title || parsedBDInfo?.discTitle || selectedSource?.name || 'Untitled';
  const filenamePreview = draft ? buildFilenamePreview(draft, fallbackTitle) : '';
  const effectiveOutputFilename = filenameEdited ? outputFilename : filenamePreview;
  const outputPath = `${draft?.outputDir || sessionOutputDir || '/remux'}/${effectiveOutputFilename}`;
  const layoutContext = {
    source: selectedSource?.name || text.layout.pendingValue,
    playlist: parsedBDInfo?.playlistName || text.layout.pendingValue,
    output: effectiveOutputFilename || text.layout.pendingValue,
    task: currentJob
      ? text.status[currentJob.status]
      : authStatus === 'authenticated'
        ? text.layout.readyState
        : text.layout.lockedState,
  };

  const latestWorkflowStateRef = useRef<PersistedWorkflowState>({
    step,
    sources,
    selectedSourceId,
    bdinfoText,
    parsedBDInfo,
    resolveWarnings,
    draft,
    filenamePreview,
    outputFilename: effectiveOutputFilename,
    filenameEdited,
    currentJobId: currentWorkflowJobId,
  });
  latestWorkflowStateRef.current = {
    step,
    sources,
    selectedSourceId,
    bdinfoText,
    parsedBDInfo,
    resolveWarnings,
    draft,
    filenamePreview,
    outputFilename: effectiveOutputFilename,
    filenameEdited,
    currentJobId: currentWorkflowJobId,
  };

  const currentJobSnapshotRequestRef = useRef(0);
  const currentLogJobIdRef = useRef<string | null>(null);
  const currentLogOffsetRef = useRef(0);
  const currentLogTextRef = useRef('');
  const armedCompletionJobIdRef = useRef<string | null>(null);
  const alertedCompletionJobIdRef = useRef<string | null>(null);
  const previousSeenJobIdRef = useRef<string | null>(null);
  const previousSeenJobStatusRef = useRef<Job['status'] | null>(null);
  const completionAlertGenerationRef = useRef(0);

  useEffect(() => {
    saveStoredLocale(locale);
  }, [locale]);

  const resetCompletionAlertState = () => {
    completionAlertGenerationRef.current += 1;
    armedCompletionJobIdRef.current = null;
    alertedCompletionJobIdRef.current = null;
    previousSeenJobIdRef.current = null;
    previousSeenJobStatusRef.current = null;
  };

  const resetLogRefs = () => {
    currentLogJobIdRef.current = null;
    currentLogOffsetRef.current = 0;
    currentLogTextRef.current = '';
  };

  const persistWorkflowState = (jobId: string | null) => {
    if (authStatusRef.current !== 'authenticated') {
      return;
    }
    saveStoredWorkflowState({
      ...latestWorkflowStateRef.current,
      currentJobId: jobId,
    });
  };

  const trackCurrentWorkflowJob = (jobId: string | null) => {
    currentWorkflowJobIdRef.current = jobId;
    setCurrentWorkflowJobId(jobId);
    persistWorkflowState(jobId);
  };

  useEffect(() => {
    if (authStatus !== 'authenticated') {
      return;
    }
    persistWorkflowState(currentWorkflowJobId);
  }, [
    authStatus,
    step,
    sources,
    selectedSourceId,
    bdinfoText,
    parsedBDInfo,
    resolveWarnings,
    draft,
    filenamePreview,
    effectiveOutputFilename,
    filenameEdited,
    currentWorkflowJobId,
  ]);

  const invalidateCurrentJobSnapshots = () => {
    currentJobSnapshotRequestRef.current += 1;
  };

  const clearInactiveCurrentJobSnapshot = (force = false) => {
    if (!force && currentJob?.status === 'running') {
      return;
    }
    invalidateCurrentJobSnapshots();
    resetCompletionAlertState();
    resetLogRefs();
    trackCurrentWorkflowJob(null);
    setCurrentJob(null);
    setCurrentJobLog('');
    setSubmitError(null);
    setOverwriteConflictPath(null);
  };

  const resetWorkflowState = () => {
    clearInactiveCurrentJobSnapshot(true);
    setSelectedSourceId(null);
    setBdinfoText('');
    setParsedBDInfo(null);
    setResolveWarnings([]);
    setBdinfoError(null);
    setDraft(null);
    setOutputFilename('');
    setFilenameEdited(false);
    setOverwriteConflictPath(null);
    setSubmittingJob(false);
    setStoppingJob(false);
    setScanError(null);
  };

  const handleUnauthorized = () => {
    authStatusRef.current = 'unauthenticated';
    resetWorkflowState();
    saveStoredWorkflowState(null);
    setSources([]);
    setLoginError(null);
    setAuthStatus('unauthenticated');
    setStep('login');
  };

  const loadCurrentJobSnapshot = async ({ resetLog = false }: { resetLog?: boolean } = {}) => {
    const requestId = currentJobSnapshotRequestRef.current + 1;
    currentJobSnapshotRequestRef.current = requestId;
    const params =
      !resetLog && currentLogJobIdRef.current
        ? { logJobId: currentLogJobIdRef.current, logOffset: currentLogOffsetRef.current }
        : undefined;
    const snapshot = await api.currentJob(params);
    return { requestId, snapshot };
  };

  const applyCurrentJobSnapshot = ({
    requestId,
    snapshot,
  }: {
    requestId: number;
    snapshot: CurrentJobSnapshot;
  }) => {
    if (requestId !== currentJobSnapshotRequestRef.current) {
      return false;
    }

    const nextJob = snapshot.job;
    const previousJobId = previousSeenJobIdRef.current;
    const previousJobStatus = previousSeenJobStatusRef.current;
    const nextJobId = nextJob?.id ?? null;
    const nextJobStatus = nextJob?.status ?? null;

    if (!nextJob) {
      resetLogRefs();
      if (currentWorkflowJobIdRef.current !== null) {
        trackCurrentWorkflowJob(null);
      }
      previousSeenJobIdRef.current = null;
      previousSeenJobStatusRef.current = null;
      setCurrentJob(null);
      setCurrentJobLog('');
      return true;
    }

    if (nextJob.status === 'running') {
      trackCurrentWorkflowJob(nextJob.id);
    } else if (currentWorkflowJobIdRef.current !== nextJob.id) {
      resetLogRefs();
      trackCurrentWorkflowJob(null);
      previousSeenJobIdRef.current = null;
      previousSeenJobStatusRef.current = null;
      setCurrentJob(null);
      setCurrentJobLog('');
      return true;
    }

    const nextLog =
      snapshot.logReset || currentLogJobIdRef.current !== nextJob.id
        ? snapshot.logChunk
        : currentLogTextRef.current + snapshot.logChunk;
    currentLogJobIdRef.current = nextJob.id;
    currentLogOffsetRef.current = snapshot.nextLogOffset;
    currentLogTextRef.current = nextLog;

    if (
      armedCompletionJobIdRef.current === nextJob.id &&
      alertedCompletionJobIdRef.current !== nextJob.id &&
      previousJobId === nextJob.id &&
      previousJobStatus === 'running' &&
      nextJob.status === 'succeeded'
    ) {
      alertedCompletionJobIdRef.current = nextJob.id;
      const completionAlertGeneration = completionAlertGenerationRef.current;
      void playRemuxCompletionChime().catch(() => undefined);
      if (
        completionAlertGenerationRef.current !== completionAlertGeneration ||
        alertedCompletionJobIdRef.current !== nextJob.id
      ) {
        return false;
      }
      const latestMessages = latestMessagesRef.current;
      showRemuxCompletionNotification({
        title: latestMessages.review.remuxCompletedNotificationTitle,
        body: latestMessages.review.remuxCompletedNotificationBody(nextJob.outputName),
      });
    }

    previousSeenJobIdRef.current = nextJobId;
    previousSeenJobStatusRef.current = nextJobStatus;
    setCurrentJob(nextJob);
    setCurrentJobLog(nextLog);
    return true;
  };

  const refreshCurrentJob = async ({ resetLog = false }: { resetLog?: boolean } = {}) => {
    try {
      const result = await loadCurrentJobSnapshot({ resetLog });
      applyCurrentJobSnapshot(result);
    } catch (error) {
      if (error instanceof UnauthorizedError) {
        handleUnauthorized();
        return;
      }
    }
  };

  const refreshCurrentJobRef = useRef(refreshCurrentJob);
  refreshCurrentJobRef.current = refreshCurrentJob;

  useEffect(() => {
    let cancelled = false;
    const bootstrapSession = async () => {
      try {
        const session = await api.getSession();
        if (cancelled) {
          return;
        }
        if (!session.authenticated) {
          handleUnauthorized();
          return;
        }
        authStatusRef.current = 'authenticated';
        setSessionOutputDir(session.outputDir || '/remux');
        setAuthStatus('authenticated');
        await refreshCurrentJobRef.current({ resetLog: true });
      } catch {
        if (!cancelled) {
          handleUnauthorized();
        }
      }
    };
    void bootstrapSession();

    return () => {
      cancelled = true;
    };
  }, []);

  const isJobRunning = currentJob?.status === 'running';

  useEffect(() => {
    if (authStatus !== 'authenticated' || !isJobRunning || submittingJob || stoppingJob) {
      return;
    }

    const interval = window.setInterval(() => {
      void refreshCurrentJobRef.current();
    }, 1500);

    return () => {
      window.clearInterval(interval);
    };
  }, [authStatus, isJobRunning, submittingJob, stoppingJob]);

  const handleLogin = async (password: string) => {
    try {
      const session = await api.login(password);
      setLoginError(null);
      authStatusRef.current = 'authenticated';
      setSessionOutputDir(session.outputDir || '/remux');
      setAuthStatus('authenticated');
      setStep('scan');
      void refreshCurrentJob({ resetLog: true });
    } catch (error) {
      if (error instanceof ApiError && error.status === 429 && error.code === 'too_many_requests') {
        setLoginError(text.app.loginRateLimited);
        return;
      }
      setLoginError(error instanceof Error ? error.message : text.app.loginFailed);
    }
  };

  const handleScan = async (preserveSelection = true) => {
    setScanning(true);
    setScanError(null);
    try {
      const scannedSources = await api.listSources();
      setSources(scannedSources);
      if (scannedSources.length === 0) {
        setSelectedSourceId(null);
      } else if (!preserveSelection) {
        setSelectedSourceId(null);
      } else if (!selectedSourceId || !scannedSources.some((source) => source.id === selectedSourceId)) {
        setSelectedSourceId(scannedSources[0].id);
      }
      if (step === 'bdinfo' && !scannedSources.some((source) => source.id === selectedSourceId)) {
        setStep('scan');
      }
    } catch (error) {
      if (error instanceof UnauthorizedError) {
        handleUnauthorized();
        return;
      }
      setScanError(error instanceof Error ? error.message : text.app.scanFailed);
    } finally {
      setScanning(false);
    }
  };

  const handleStartNextRemux = async () => {
    resetWorkflowState();
    setStep('scan');
    await handleScan(false);
  };

  const handleSourceSelect = (sourceId: string) => {
    clearInactiveCurrentJobSnapshot();
    setSelectedSourceId(sourceId);
    setParsedBDInfo(null);
    setResolveWarnings([]);
    setBdinfoText('');
    setBdinfoError(null);
    setDraft(null);
    setOutputFilename('');
    setFilenameEdited(false);
    setOverwriteConflictPath(null);
  };

  const handleParseBDInfo = async () => {
    if (!selectedSource) {
      return;
    }
    if (currentJob?.status === 'running') {
      setBdinfoError(text.app.currentJobRunning);
      return;
    }

    setParsingBDInfo(true);
    setBdinfoError(null);
    try {
      const resolved = await api.resolveSource(selectedSource.id, bdinfoText);
      const nextDraft = normalizeDraft(resolved.draft, sessionOutputDir);
      if (!nextDraft.video.name?.trim()) {
        nextDraft.video = {
          ...nextDraft.video,
          name: formatVideoSourceAttributes(nextDraft.video) || 'Main Video',
        };
      }
      const parsed = resolved.bdinfo;
      setParsedBDInfo(parsed);
      setResolveWarnings(resolved.warnings ?? []);
      setDraft(nextDraft);
      setOutputFilename('');
      setFilenameEdited(false);
      setOverwriteConflictPath(null);
      setStep('editor');
    } catch (error) {
      if (error instanceof UnauthorizedError) {
        handleUnauthorized();
        return;
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'task_already_running') {
        setBdinfoError(text.app.currentJobRunning);
        void refreshCurrentJob({ resetLog: true });
        return;
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'resolve_in_progress') {
        setBdinfoError(text.app.resolveInProgress);
        return;
      }
      setBdinfoError(error instanceof Error ? error.message : text.app.bdinfoParseFailed);
    } finally {
      setParsingBDInfo(false);
    }
  };

  const handleSubmitJob = async (options?: { overwrite?: boolean }) => {
    if (!selectedSource || !parsedBDInfo || !draft) {
      return;
    }

    const finalFilename = effectiveOutputFilename.trim();
    const filenameErr = validateOutputFilename(finalFilename);
    if (filenameErr) {
      setSubmitError(text.editor.filenameErrors[filenameErr]);
      return;
    }
    if (currentJob?.status === 'running') {
      setSubmitError(text.app.currentJobRunning);
      return;
    }

    invalidateCurrentJobSnapshots();
    setSubmittingJob(true);
    setSubmitError(null);
    setOverwriteConflictPath(null);
    setCurrentJob(null);
    setCurrentJobLog('');
    resetLogRefs();
    void prepareRemuxCompletionAlerts().catch(() => undefined);
    try {
      const startedJob = await api.submitJob({
        sourceId: selectedSource.id,
        playlistName: draft.playlistName || parsedBDInfo.playlistName,
        outputFilename: finalFilename,
        overwrite: options?.overwrite ? true : undefined,
        title: fallbackTitle,
        video: draft.video,
        audio: draft.audio,
        subtitles: draft.subtitles,
      });
      trackCurrentWorkflowJob(startedJob.id);
      currentLogJobIdRef.current = startedJob.id;
      currentLogOffsetRef.current = 0;
      currentLogTextRef.current = '';
      armedCompletionJobIdRef.current = startedJob.id;
      alertedCompletionJobIdRef.current = null;
      previousSeenJobIdRef.current = startedJob.id;
      previousSeenJobStatusRef.current = startedJob.status;
      setCurrentJob(startedJob);
      setCurrentJobLog('');
      setStep('review');

      const result = await loadCurrentJobSnapshot({ resetLog: true });
      if (result.snapshot.job && result.snapshot.job.id === startedJob.id) {
        applyCurrentJobSnapshot(result);
      }
    } catch (error) {
      if (error instanceof UnauthorizedError) {
        handleUnauthorized();
        return;
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'output_file_exists') {
        setOverwriteConflictPath(error.path || outputPath);
        setSubmitError(null);
        return;
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'task_already_running') {
        setSubmitError(text.app.currentJobRunning);
        void refreshCurrentJob({ resetLog: true });
        return;
      }
      if (error instanceof ApiError && error.status === 409 && error.code === 'resolve_in_progress') {
        setSubmitError(text.app.resolveInProgress);
        return;
      }
      setSubmitError(error instanceof Error ? error.message : text.app.submitFailed);
    } finally {
      setSubmittingJob(false);
    }
  };

  const handleStopCurrentJob = async () => {
    if (!currentJob || currentJob.status !== 'running' || submittingJob || stoppingJob) {
      return;
    }

    invalidateCurrentJobSnapshots();
    setStoppingJob(true);
    setSubmitError(null);
    try {
      await api.stopCurrentJob();
      const result = await loadCurrentJobSnapshot();
      applyCurrentJobSnapshot(result);
    } catch (error) {
      if (error instanceof UnauthorizedError) {
        handleUnauthorized();
        return;
      }
      try {
        const result = await loadCurrentJobSnapshot();
        const applied = applyCurrentJobSnapshot(result);
        if (applied && result.snapshot.job && result.snapshot.job.status !== 'running') {
          setSubmitError(null);
          return;
        }
      } catch (refreshError) {
        if (refreshError instanceof UnauthorizedError) {
          handleUnauthorized();
          return;
        }
      }
      setSubmitError(text.app.stopFailed);
    } finally {
      setStoppingJob(false);
    }
  };

  return {
    locale,
    step,
    currentStep,
    authStatus,
    sources,
    selectedSourceId,
    selectedSource,
    scanning,
    bdinfoText,
    parsedBDInfo,
    resolveWarnings,
    bdinfoError,
    scanError,
    loginError,
    parsingBDInfo,
    draft,
    filenamePreview,
    filenameEdited,
    outputFilename: effectiveOutputFilename,
    submittingJob,
    stoppingJob,
    submitError,
    overwriteConflictPath,
    currentJob,
    currentJobLog,
    outputPath,
    layoutContext,
    toggleLocale: () => setLocale((current) => (current === 'zh' ? 'en' : 'zh')),
    goToStep: (nextStep: WorkflowStep) => setStep(nextStep),
    openActiveJob: () => setStep('review'),
    setBdinfoText,
    updateOutputFilename: (value: string) => {
      setFilenameEdited(true);
      setOutputFilename(value);
      setOverwriteConflictPath(null);
    },
    resetOutputFilename: () => {
      setFilenameEdited(false);
      setOutputFilename('');
      setOverwriteConflictPath(null);
    },
    updateDraft: (nextDraft: Draft) => {
      setDraft(normalizeDraft(nextDraft, sessionOutputDir));
      setOverwriteConflictPath(null);
    },
    clearOverwriteConflict: () => setOverwriteConflictPath(null),
    handleLogin,
    handleScan,
    handleSourceSelect,
    handleParseBDInfo,
    handleSubmitJob,
    handleStopCurrentJob,
    handleStartNextRemux,
  };
}
