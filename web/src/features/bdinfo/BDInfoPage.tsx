import { AlertCircle, ArrowLeft, ArrowRight, ChevronRight, Loader2, X } from 'lucide-react';
import type { ParsedBDInfo, SourceEntry } from '../../api/types';
import { Button } from '../../components/Button';
import { getMessages, type Locale } from '../../i18n';
import { sampleBDInfo } from './sampleBDInfo';

type BDInfoPageProps = {
  locale?: Locale;
  source: SourceEntry;
  bdinfoText: string;
  parsed: ParsedBDInfo | null;
  error: string | null;
  loading: boolean;
  onBack: () => void;
  onTextChange: (value: string) => void;
  onSubmit: () => Promise<void> | void;
};

export function BDInfoPage({
  locale = 'zh',
  bdinfoText,
  error,
  loading,
  onBack,
  onTextChange,
  onSubmit,
}: BDInfoPageProps) {
  const text = getMessages(locale);

  return (
    <section className="space-y-3 sm:space-y-4">
      <h1 className="text-lg font-semibold tracking-tight text-zinc-900 dark:text-zinc-100">{text.bdinfo.title}</h1>

      <div className="rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 p-2 sm:p-5 shadow-xs space-y-2.5 sm:space-y-4">
        <div className="relative">
          <textarea
            value={bdinfoText}
            onChange={(event) => onTextChange(event.target.value)}
            rows={14}
            placeholder={text.bdinfo.placeholder}
            aria-label={text.bdinfo.placeholder}
            className="w-full min-h-56 sm:min-h-72 rounded-md border border-zinc-200 dark:border-zinc-700 bg-zinc-50/50 dark:bg-zinc-950/70 p-2.5 sm:p-3.5 font-mono text-base sm:text-[13px] leading-relaxed text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-500 focus:bg-white dark:focus:bg-zinc-950 focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition resize-y"
          />
          {bdinfoText && !loading ? (
            <button
              type="button"
              onClick={() => onTextChange('')}
              aria-label={text.bdinfo.clearButton}
              className="absolute top-2 right-2 sm:top-2.5 sm:right-2.5 rounded-sm p-1.5 text-zinc-400 hover:text-zinc-700 hover:bg-zinc-100 dark:text-zinc-500 dark:hover:text-zinc-200 dark:hover:bg-zinc-800 cursor-pointer transition-colors"
            >
              <X className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          ) : null}
        </div>

        {loading ? (
          <div className="flex items-center gap-2.5 rounded-md border border-blue-200/80 dark:border-blue-800/70 bg-blue-50/60 dark:bg-blue-950/50 px-2.5 sm:px-3.5 py-2 sm:py-2.5 text-xs text-blue-800 dark:text-blue-200">
            <Loader2 className="h-4 w-4 shrink-0 animate-spin text-blue-600 dark:text-blue-400" aria-hidden="true" />
            <span>{text.bdinfo.resolvingHint}</span>
          </div>
        ) : null}

        {error ? (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md border border-red-200 dark:border-red-900/70 bg-red-50/70 dark:bg-red-950/50 px-2.5 sm:px-3.5 py-2 sm:py-2.5 text-xs text-red-700 dark:text-red-300"
          >
            <AlertCircle className="h-4 w-4 shrink-0 mt-0.5" aria-hidden="true" />
            <span className="break-words">{error}</span>
          </div>
        ) : null}

        <div className="flex items-center justify-between gap-2 sm:gap-3">
          <Button variant="subtle" onClick={onBack}>
            <ArrowLeft className="h-4 w-4" aria-hidden="true" />
            <span>{text.bdinfo.backButton}</span>
          </Button>
          <Button onClick={() => void onSubmit()} disabled={!bdinfoText.trim() || loading}>
            {loading ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : null}
            <span>{loading ? text.bdinfo.submittingButton : text.bdinfo.submitButton}</span>
            {!loading ? <ArrowRight className="h-4 w-4" aria-hidden="true" /> : null}
          </Button>
        </div>
      </div>

      <details className="group rounded-lg border border-zinc-200/80 dark:border-zinc-800 bg-white dark:bg-zinc-900">
        <summary className="flex items-center gap-2 px-2.5 sm:px-4 py-2.5 sm:py-3 text-xs font-medium text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100 cursor-pointer select-none list-none [&::-webkit-details-marker]:hidden">
          <ChevronRight
            className="h-3.5 w-3.5 transition-transform group-open:rotate-90"
            aria-hidden="true"
          />
          <span>{text.bdinfo.sampleTitle}</span>
        </summary>
        <div className="px-2 sm:px-4 pb-2 sm:pb-4">
          <pre className="rounded-md bg-zinc-950 text-zinc-200 dark:border dark:border-zinc-800 font-mono text-xs leading-relaxed p-2.5 sm:p-3.5 overflow-auto max-h-72">
            {sampleBDInfo}
          </pre>
        </div>
      </details>
    </section>
  );
}
