import * as api from '@/api/client';
import type { MutationResult, PushMutation } from '@/api/contract.types';
import { db, type OutboxItem } from '@/data/db';
import {
  getNextOutboxItem,
  getOutboxHighWatermark,
  markOutboxAcknowledged,
  markOutboxBlocked,
  markOutboxRetryable,
} from '@/data/outbox';
import {
  captureSyncSession,
  assertCurrentSyncSession,
  assertSyncResponseAccount,
  type SyncSessionContext,
} from './sessionGuard';
import { entityTable, updateEntitySyncMeta } from '@/data/entityRegistry';

export class SyncBlockedError extends Error {
  readonly code = 'sync_blocked';
  readonly item: OutboxItem;
  constructor(item: OutboxItem, message: string) {
    super(message);
    this.item = item;
    this.name = 'SyncBlockedError';
  }
}

export class SyncRetryableError extends Error {
  readonly code = 'sync_retryable';
  readonly item: OutboxItem;
  constructor(item: OutboxItem, message: string) {
    super(message);
    this.item = item;
    this.name = 'SyncRetryableError';
  }
}

function validateResult(item: OutboxItem, result: MutationResult | undefined): MutationResult {
  if (!result || result.mutation_id !== item.mutationId)
    throw new Error('Sync push returned an invalid mutation result');
  if (
    (result.status === 'applied' || result.status === 'duplicate') &&
    (result.server_seq == null || result.server_synced_at == null)
  ) {
    throw new Error(`Sync push omitted acknowledgment metadata for ${item.mutationId}`);
  }
  if (
    result.server_seq != null &&
    (!Number.isSafeInteger(result.server_seq) ||
      result.server_seq <= 0 ||
      !result.server_synced_at ||
      Number.isNaN(Date.parse(result.server_synced_at)))
  ) {
    throw new Error(`Sync push returned invalid acknowledgment metadata for ${item.mutationId}`);
  }
  return result;
}

async function applyMutationResult(
  item: OutboxItem,
  result: MutationResult,
  context: SyncSessionContext,
): Promise<'continue' | 'stop'> {
  const table = entityTable(item.entityType);
  switch (result.status) {
    case 'applied':
    case 'duplicate':
      await db.transaction('rw', [db.outbox, table], async () => {
        const current = await table.get(item.entityId);
        assertCurrentSyncSession(context);
        const hasNewerLocalRevision = await db.outbox
          .where('[accountId+localSeq]')
          .between([item.accountId, item.localSeq + 1], [item.accountId, Number.MAX_SAFE_INTEGER])
          .filter(
            (candidate) =>
              candidate.entityType === item.entityType && candidate.entityId === item.entityId,
          )
          .count();
        assertCurrentSyncSession(context);
        await markOutboxAcknowledged(item.mutationId);
        assertCurrentSyncSession(context);
        if (
          hasNewerLocalRevision === 0 &&
          (current?.serverSeq == null || result.server_seq! >= current.serverSeq)
        ) {
          await updateEntitySyncMeta(
            item.entityType,
            item.entityId,
            result.server_seq!,
            result.server_synced_at!,
          );
        }
        assertCurrentSyncSession(context);
      });
      return 'continue';
    case 'retryable_error':
      await db.transaction('rw', db.outbox, async () => {
        assertCurrentSyncSession(context);
        await markOutboxRetryable(
          item.mutationId,
          result.error_message ?? 'Retryable server error',
        );
        assertCurrentSyncSession(context);
      });
      throw new SyncRetryableError(item, result.error_message ?? 'Retryable server error');
    case 'rejected':
      await db.transaction('rw', db.outbox, async () => {
        assertCurrentSyncSession(context);
        await markOutboxBlocked(item.mutationId, result.error_message ?? 'Rejected by server');
        assertCurrentSyncSession(context);
      });
      throw new SyncBlockedError(item, result.error_message ?? 'Rejected by server');
  }
}

/** Pushes one immutable envelope at a time, in account-local FIFO order. */
export async function pushOutbox(
  deviceId: string,
  accountId: string,
  context: SyncSessionContext = captureSyncSession(accountId),
): Promise<void> {
  assertCurrentSyncSession(context);
  const throughLocalSeq = await getOutboxHighWatermark(accountId);
  assertCurrentSyncSession(context);
  if (throughLocalSeq == null) return;
  while (true) {
    assertCurrentSyncSession(context);
    const item = await getNextOutboxItem(accountId, throughLocalSeq);
    assertCurrentSyncSession(context);
    if (!item) return;
    if (item.status === 'blocked')
      throw new SyncBlockedError(item, item.lastError ?? 'Mutation needs attention');

    // IndexedDB is a persistence boundary, not a validator: historical and repaired
    // envelopes may predate current types. Send the exact stored snapshot for
    // idempotency; server validation still decides whether it can be applied.
    const mutation = {
      mutation_id: item.mutationId,
      entity_type: item.entityType,
      operation: item.operation,
      entity_id: item.entityId,
      payload: item.payload,
    } as PushMutation;
    const response = await api.pushMutations({
      expected_account_id: context.accountId,
      device_id: deviceId,
      mutations: [mutation],
    });
    assertSyncResponseAccount(response, context);
    if (response.results.length !== 1)
      throw new Error('Sync push returned an incomplete result set');
    const result = validateResult(item, response.results[0]);
    await applyMutationResult(item, result, context);
  }
}
