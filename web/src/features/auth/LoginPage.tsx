import { FormEvent, useState } from 'react';
import { Disc3, Eye, EyeOff } from 'lucide-react';
import { Button } from '../../components/Button';
import { getMessages, type Locale } from '../../i18n';

type LoginPageProps = {
  locale?: Locale;
  onSuccess: (password: string) => Promise<void> | void;
  error?: string | null;
};

export function LoginPage({ locale = 'zh', onSuccess, error: externalError }: LoginPageProps) {
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const text = getMessages(locale);

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!password.trim()) {
      setError(text.login.passwordRequired);
      return;
    }

    setError(null);
    await onSuccess(password.trim());
  };

  return (
    <main className="flex-1 grid place-items-center px-2.5 sm:px-4 py-6 sm:py-8">
      <div className="w-full max-w-sm rounded-lg border border-zinc-200/90 dark:border-zinc-800 bg-white dark:bg-zinc-900 p-4 sm:p-7 shadow-xs">
        <div className="mx-auto mb-4 h-10 w-10 rounded-md bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900 grid place-items-center">
          <Disc3 className="h-5 w-5" aria-hidden="true" />
        </div>
        <h1 className="text-xl font-semibold tracking-tight text-zinc-900 dark:text-zinc-100 text-center mb-6">
          {text.login.title}
        </h1>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label htmlFor="password" className="block text-xs font-medium text-zinc-600 dark:text-zinc-400 mb-1.5">
              {text.login.passwordLabel}
            </label>
            <div className="relative">
              <input
                id="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
                placeholder={text.login.passwordPlaceholder}
                className="w-full h-10 rounded-md border border-zinc-200 dark:border-zinc-700 bg-white dark:bg-zinc-950 pl-3 pr-10 text-base sm:text-sm text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-500 focus:border-blue-500 dark:focus:border-blue-400 focus:ring-3 focus:ring-blue-500/15 dark:focus:ring-blue-400/20 focus:outline-none transition"
              />
              <button
                type="button"
                onClick={() => setShowPassword((current) => !current)}
                aria-label={showPassword ? text.login.hidePassword : text.login.showPassword}
                className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-zinc-400 hover:text-zinc-700 dark:text-zinc-500 dark:hover:text-zinc-200 cursor-pointer"
              >
                {showPassword ? (
                  <EyeOff className="h-4 w-4" aria-hidden="true" />
                ) : (
                  <Eye className="h-4 w-4" aria-hidden="true" />
                )}
              </button>
            </div>
          </div>
          {error ? (
            <p className="text-xs text-red-600 dark:text-red-400" role="alert">
              {error}
            </p>
          ) : null}
          {externalError ? (
            <p className="text-xs text-red-600 dark:text-red-400" role="alert">
              {externalError}
            </p>
          ) : null}
          <Button type="submit" className="w-full h-10">
            {text.login.continueButton}
          </Button>
        </form>
      </div>
    </main>
  );
}
