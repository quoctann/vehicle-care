import { generateDeterministicId } from '@/lib/uuid';
import { isValidOdometerKm, validateReminderInterval } from '@/domain/validation';
import type { ReminderConfig } from '@/domain/types';
import { db } from '../db';
import { enqueueEntity, patchEntity } from './entityWrites';
import { assertPartTypeActive, assertVehicleOwned } from './ownership';

/** A3: unique (vehicleId, partTypeId) trong số reminder CHƯA tombstone — Dexie không có partial unique index nên enforce ở đây. */
async function assertNoActiveDuplicate(
  vehicleId: string,
  partTypeId: string,
  excludeId?: string,
): Promise<void> {
  const existing = await db.reminderConfigs
    .where('[vehicleId+partTypeId]')
    .equals([vehicleId, partTypeId])
    .toArray();
  const activeDuplicate = existing.find((r) => r.deletedAt == null && r.id !== excludeId);
  if (activeDuplicate) {
    throw new Error(
      `Reminder cho part type này đã tồn tại trên xe (id=${activeDuplicate.id}) — hãy sửa thay vì tạo mới.`,
    );
  }
}

function assertValidInterval(intervalKm: number | null, intervalDays: number | null): void {
  const validation = validateReminderInterval(intervalKm, intervalDays);
  if (!validation.valid) throw new Error(`Interval không hợp lệ: ${validation.error}`);
}

export async function createReminderConfig(input: {
  accountId: string;
  vehicleId: string;
  partTypeId: string;
  intervalKm: number | null;
  intervalDays: number | null;
  baselineOdometerKm: number | null;
  baselineDate: string | null;
}): Promise<ReminderConfig> {
  if (input.baselineOdometerKm != null && !isValidOdometerKm(input.baselineOdometerKm))
    throw new Error('Baseline odometer must be between 0 and 99999999.99.');
  assertValidInterval(input.intervalKm, input.intervalDays);

  const now = new Date().toISOString();
  const id = await generateDeterministicId(
    `${input.accountId}\0${input.vehicleId}\0${input.partTypeId}`,
  );
  const reminder: ReminderConfig = {
    id,
    accountId: input.accountId,
    vehicleId: input.vehicleId,
    partTypeId: input.partTypeId,
    intervalKm: input.intervalKm,
    intervalDays: input.intervalDays,
    baselineOdometerKm: input.baselineOdometerKm,
    baselineDate: input.baselineDate,
    enabled: true,
    deletedAt: null,
    createdAtClient: now,
    serverSyncedAt: null,
    serverSeq: null,
  };

  await db.transaction(
    'rw',
    [db.vehicles, db.partTypes, db.reminderConfigs, db.outbox, db.syncMeta],
    async () => {
      await assertVehicleOwned(input.accountId, input.vehicleId);
      await assertPartTypeActive(input.accountId, input.partTypeId);
      await assertNoActiveDuplicate(input.vehicleId, input.partTypeId);
      const existing = await db.reminderConfigs.get(id);
      if (existing && (existing.accountId !== input.accountId || existing.deletedAt == null)) {
        throw new Error('Reminder config already exists.');
      }
      await db.reminderConfigs.put(
        existing ? { ...reminder, createdAtClient: existing.createdAtClient } : reminder,
      );
      await enqueueEntity(
        'reminder_config',
        existing?.serverSeq != null ? 'update' : 'create',
        reminder,
      );
    },
  );
  return reminder;
}

async function writeReminderPatch(
  accountId: string,
  id: string,
  patch: Partial<ReminderConfig>,
): Promise<void> {
  await patchEntity('reminder_config', accountId, id, patch, {
    validate: (updated) => {
      if (updated.deletedAt == null) assertValidInterval(updated.intervalKm, updated.intervalDays);
    },
  });
}

export function updateReminderConfig(
  accountId: string,
  id: string,
  patch: Partial<Pick<ReminderConfig, 'intervalKm' | 'intervalDays' | 'enabled'>>,
): Promise<void> {
  return writeReminderPatch(accountId, id, patch);
}

/** Tombstone — không xóa vật lý. */
export function deleteReminderConfig(accountId: string, id: string): Promise<void> {
  return writeReminderPatch(accountId, id, { deletedAt: new Date().toISOString() });
}
