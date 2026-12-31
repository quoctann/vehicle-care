import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Textarea } from '@/components/ui/textarea';
import { useSyncMeta } from '@/hooks/useSyncMeta';
import { listOutboxForAccount, repairBlockedMutation } from '@/data/outbox';
import { useOnlineStatus } from '@/hooks/useOnlineStatus';
import { useOutboxState } from '@/hooks/useOutboxPendingCount';
import { formatTime } from '@/lib/formatters';
import { getUserError } from '@/lib/userError';
import { requestAppUpdate } from '@/pwa/appUpdate';
import { useSessionStore } from '@/stores/useSessionStore';
import { useSyncStore } from '@/stores/useSyncStore';
import { restoreFromServer } from '@/sync/restore';
import { runSync } from '@/sync/syncOrchestrator';
import { useLiveQuery } from 'dexie-react-hooks';
import { AlertCircle, CircleCheck, CloudDownload, CloudOff, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';

export function SyncStatusBadge() {
  const { t } = useTranslation();
  const authenticated = useSessionStore((state) => state.status === 'authenticated');
  const accountId = useSessionStore((state) => state.account?.id);
  const timezone = useSessionStore((state) => state.account?.timezone);
  const outboxState = useOutboxState(accountId);
  const outbox =
    useLiveQuery(
      () => (accountId ? listOutboxForAccount(accountId) : Promise.resolve([])),
      [accountId],
      [],
    ) ?? [];
  const { meta: syncMeta } = useSyncMeta(accountId);
  const online = useOnlineStatus();
  const status = useSyncStore((state) => state.status);
  const lastSyncedAt = useSyncStore((state) => state.lastSyncedAt);
  const lastError = useSyncStore((state) => state.lastError);
  const [recoveryOpen, setRecoveryOpen] = useState(false);
  const blocked = outbox.filter((item) => item.status === 'blocked');
  const firstBlocked = blocked[0];
  const [draft, setDraft] = useState('');
  const [draftMutationId, setDraftMutationId] = useState<string | null>(null);
  const displayedDraft =
    firstBlocked && draftMutationId === firstBlocked.mutationId
      ? draft
      : firstBlocked
        ? JSON.stringify(firstBlocked.payload, null, 2)
        : '';

  if (!authenticated) return null;

  const updateRequired = status === 'update_required';
  const errorDetail = updateRequired ? t('sync.updateRequiredDescription') : lastError;

  let label = t('sync.now');
  let icon = <RefreshCw />;
  if (status === 'syncing') {
    label = t('sync.syncing');
    icon = <RefreshCw className="animate-spin" />;
  } else if (!online) {
    label = t('sync.offline');
    icon = <CloudOff />;
  } else if (updateRequired) {
    label = t('sync.updateRequired');
    icon = <CloudDownload />;
  } else if (status === 'blocked' || outboxState.blocked > 0) {
    label = t('sync.blocked', { count: outboxState.blocked });
    icon = <AlertCircle />;
  } else if (status === 'retryable' || outboxState.retryable > 0) {
    label = t('sync.retry');
    icon = <RefreshCw />;
  } else if (status === 'error') {
    label = t('sync.failed');
    icon = <AlertCircle />;
  } else if (status === 'synced' && lastSyncedAt) {
    label = t('sync.syncedAt', { time: formatTime(lastSyncedAt, timezone) });
    icon = <CircleCheck />;
  }

  if (outboxState.pending > 0 && status !== 'blocked' && status !== 'retryable' && !updateRequired)
    label = t('sync.pending', { count: outboxState.pending });

  const canRetry =
    online && outboxState.blocked === 0 && (status === 'retryable' || outboxState.retryable > 0);
  const openRecovery =
    updateRequired ||
    syncMeta?.operation === 'restore_failed' ||
    status === 'blocked' ||
    outboxState.blocked > 0 ||
    (status === 'error' && !canRetry);

  async function handleRepair() {
    if (!firstBlocked || !accountId) return;
    try {
      const payload = JSON.parse(displayedDraft) as Record<string, unknown>;
      await repairBlockedMutation(firstBlocked.mutationId, payload);
      useSyncStore.getState().setPending();
      setRecoveryOpen(false);
    } catch (error) {
      // The editor shows raw JSON, so naming the raw field is what helps here.
      toast.error(t('sync.repairFailed'), {
        description: error instanceof Error ? error.message : undefined,
      });
    }
  }

  async function handleUpdate() {
    try {
      await requestAppUpdate();
    } catch {
      toast.error(t('common.unknownError'));
    }
  }

  async function handleRestore() {
    if (!accountId || !window.confirm(t('sync.restoreConfirm'))) return;
    try {
      await restoreFromServer(accountId);
      setRecoveryOpen(false);
    } catch (error) {
      toast.error(getUserError(error, t));
    }
  }

  return (
    <>
      {/* Gộp 2 nút thành 1 nhóm duy nhất — KHÔNG leak 2 button sibling ra ngoài,
          nếu không parent dùng `justify-between` (vd header desktop của HomePage)
          sẽ dàn đều chúng ra giữa hàng thay vì giữ nhóm bên phải. */}
      <div className="flex items-center gap-2.5">
        <Button
          type="button"
          variant={status === 'error' ? 'destructive' : 'outline'}
          size="sm"
          className="max-w-[11rem] shrink-0"
          disabled={!online || status === 'syncing' || status === 'restoring'}
          onClick={() => {
            if (openRecovery) setRecoveryOpen(true);
            else void runSync().catch(() => undefined);
          }}
          title={errorDetail ?? label}
          aria-label={errorDetail ? `${label}: ${errorDetail}` : label}
          aria-live="polite"
        >
          {icon}
          <span className="truncate">{label}</span>
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          disabled={status === 'syncing' || status === 'restoring'}
          onClick={() => setRecoveryOpen(true)}
          title={t('sync.recoveryTitle')}
          aria-label={t('sync.recoveryTitle')}
        >
          <CloudDownload className="size-4" />
        </Button>
      </div>
      <Dialog open={recoveryOpen} onOpenChange={setRecoveryOpen}>
        <DialogContent className="max-h-[min(90dvh,42rem)] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>
              {updateRequired ? t('sync.updateRequired') : t('sync.recoveryTitle')}
            </DialogTitle>
            <DialogDescription>
              {updateRequired ? t('sync.updateRequiredDescription') : t('sync.recoveryDescription')}
            </DialogDescription>
          </DialogHeader>
          {firstBlocked ? (
            <div className="space-y-3">
              <div className="rounded-lg border bg-muted/30 p-3 text-xs">
                <p className="font-medium">
                  {firstBlocked.entityType} · {firstBlocked.entityId}
                </p>
                <p className="mt-1 text-muted-foreground">
                  {firstBlocked.lastError ?? t('sync.blockedReason')}
                </p>
              </div>
              <Textarea
                value={displayedDraft}
                onChange={(event) => {
                  setDraftMutationId(firstBlocked.mutationId);
                  setDraft(event.target.value);
                }}
                className="min-h-40 font-mono text-xs"
                aria-label={t('sync.repairPayload')}
              />
              <Button type="button" className="w-full" onClick={() => void handleRepair()}>
                {t('sync.repair')}
              </Button>
            </div>
          ) : null}
          <DialogFooter>
            {/* A restore would wipe local data and then stop at the same change. */}
            {updateRequired ? (
              <Button type="button" disabled={!online} onClick={() => void handleUpdate()}>
                {t('sync.updateApp')}
              </Button>
            ) : (
              <Button
                type="button"
                variant="outline"
                disabled={!online || status === 'restoring'}
                onClick={() => void handleRestore()}
              >
                {t('sync.restoreFromServer')}
              </Button>
            )}
            {!firstBlocked && canRetry ? (
              <Button
                type="button"
                onClick={() => {
                  setRecoveryOpen(false);
                  void runSync().catch(() => undefined);
                }}
              >
                {t('sync.retry')}
              </Button>
            ) : null}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
