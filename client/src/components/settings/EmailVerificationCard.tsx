import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { VerificationResendForm } from '@/components/auth/VerificationResendForm';
import { refreshEmailActionSession } from '@/lib/emailActions';
import { type SessionAccount, useSessionStore } from '@/stores/useSessionStore';

/** Reminder only: an unverified email never blocks the app or sync. */
export function EmailVerificationCard({ account }: { account: SessionAccount }) {
  const { t } = useTranslation();
  const unverified = !account.emailVerified;

  // The mail link usually opens in another tab, so pick up the result on return.
  useEffect(() => {
    if (!unverified) return;
    const refresh = () => {
      if (document.visibilityState !== 'visible' || !navigator.onLine) return;
      void refreshEmailActionSession(useSessionStore.getState(), false);
    };
    document.addEventListener('visibilitychange', refresh);
    return () => document.removeEventListener('visibilitychange', refresh);
  }, [unverified]);

  if (!unverified) return null;

  return (
    <section
      aria-labelledby="email-verification-title"
      className="space-y-3 rounded-2xl border border-warn-border bg-card p-4 shadow-sm"
    >
      <h2 id="email-verification-title" className="font-semibold">
        {t('settings.emailUnverified')}
      </h2>
      <p className="text-sm text-muted-foreground">
        {t('settings.emailUnverifiedDescription', { email: account.email })}
      </p>
      <VerificationResendForm fixedEmail={account.email} />
    </section>
  );
}
