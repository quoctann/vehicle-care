import type { Table } from 'dexie';
import type { SyncEntityType, SyncOperationFor } from '@/api/contract.types';
import { db } from '../db';
import { entityDefinition, type EntityMap } from '../entityRegistry';
import { enqueueMutation, type EnqueueMutationParams } from '../outbox';

type MutableEntityType = Exclude<SyncEntityType, 'odometer_log'>;

/** Queues the full snapshot of an entity written in the same transaction. */
export async function enqueueEntity<E extends SyncEntityType>(
  entityType: E,
  operation: SyncOperationFor<E>,
  entity: EntityMap[E],
): Promise<void> {
  await enqueueMutation({
    accountId: entity.accountId,
    entityType,
    operation,
    entityId: entity.id,
    payload: entityDefinition(entityType).toPayload(entity),
    // TypeScript cannot relate a generic E to one member of the union; the
    // parameters above already tie operation and payload to the same entity.
  } as EnqueueMutationParams);
}

/**
 * Merges a patch into one of the account's records and queues the result, in one
 * transaction. `validate` runs inside it, so its reads see the same state; list
 * the tables it reads in `reads`.
 */
export async function patchEntity<E extends MutableEntityType>(
  entityType: E,
  accountId: string,
  id: string,
  patch: Partial<EntityMap[E]>,
  options: {
    reads?: Table[];
    validate?: (updated: EntityMap[E], current: EntityMap[E]) => void | Promise<void>;
  } = {},
): Promise<void> {
  const { label, table } = entityDefinition(entityType);
  const tables = [table, db.outbox, db.syncMeta, ...(options.reads ?? [])];
  await db.transaction('rw', tables, async () => {
    const current = await table.get(id);
    if (!current || current.accountId !== accountId) throw new Error(`${label} not found: ${id}`);
    const updated: EntityMap[E] = { ...current, ...patch };
    await options.validate?.(updated, current);
    await table.put(updated);
    await enqueueEntity(entityType, 'update' as SyncOperationFor<E>, updated);
  });
}
