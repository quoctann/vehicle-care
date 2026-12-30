import { generateId } from '@/lib/uuid';
import type { ServiceLog } from '@/domain/types';
import { db } from '../db';
import { enqueueEntity, patchEntity } from './entityWrites';
import { assertPartTypeActive, assertVehicleOwned } from './ownership';
import { isValidCost } from '@/domain/cost';
import { isValidNote, isValidOdometerKm } from '@/domain/validation';

function assertValidServiceFields(
  fields: Partial<Pick<ServiceLog, 'servicedAt' | 'odometerKmSnapshot' | 'cost' | 'note'>>,
): void {
  if (!isValidNote(fields.note)) throw new Error('Note must not exceed 2000 UTF-8 bytes.');
  if (fields.odometerKmSnapshot != null && !isValidOdometerKm(fields.odometerKmSnapshot))
    throw new Error('Service odometer must be between 0 and 99999999.99.');
  if (fields.cost != null && !isValidCost(fields.cost))
    throw new Error('Service cost must be between 0 and 99999999.99 with at most two decimals.');
  if (fields.servicedAt && Number.isNaN(Date.parse(fields.servicedAt)))
    throw new Error('Service time is invalid.');
}

/**
 * Mỗi lần hoàn tất bảo dưỡng tạo 1 ServiceLog mới — KHÔNG sửa trực tiếp
 * ReminderConfig (reminder tự tính lại bằng cách đọc ServiceLog mới nhất, xem
 * `data/queries/reminderQueries.ts` + `domain/reminder.ts`).
 *
 * `odometerKmSnapshot` để `null` khi không rõ KM tại thời điểm service — caller
 * (UI log-entry) nên luôn truyền odometer hiện tại nếu có, để reminder theo KM
 * tính ổn định về sau (khuyến nghị decision.md, không bắt buộc).
 */
export async function addServiceLog(input: {
  accountId: string;
  vehicleId: string;
  partTypeId: string;
  servicedAt?: string;
  odometerKmSnapshot: number | null;
  cost?: number | null;
  note?: string | null;
}): Promise<ServiceLog> {
  assertValidServiceFields(input);
  const now = new Date().toISOString();
  const log: ServiceLog = {
    id: generateId(),
    accountId: input.accountId,
    vehicleId: input.vehicleId,
    partTypeId: input.partTypeId,
    servicedAt: input.servicedAt ?? now,
    odometerKmSnapshot: input.odometerKmSnapshot,
    cost: input.cost ?? null,
    note: input.note ?? null,
    deletedAt: null,
    createdAtClient: now,
    serverSyncedAt: null,
    serverSeq: null,
  };
  await db.transaction(
    'rw',
    [db.vehicles, db.partTypes, db.serviceLogs, db.outbox, db.syncMeta],
    async () => {
      await assertVehicleOwned(input.accountId, input.vehicleId);
      await assertPartTypeActive(input.accountId, input.partTypeId);
      await db.serviceLogs.add(log);
      await enqueueEntity('service_log', 'create', log);
    },
  );
  return log;
}

async function writeServiceLogPatch(
  accountId: string,
  id: string,
  patch: Partial<ServiceLog>,
): Promise<void> {
  await patchEntity('service_log', accountId, id, patch, {
    reads: [db.partTypes],
    // Keeping a part type that was switched off later is still valid.
    validate: async (updated, current) => {
      if (updated.partTypeId !== current.partTypeId)
        await assertPartTypeActive(accountId, updated.partTypeId);
    },
  });
}

/** Sửa 1 lần bảo dưỡng đã ghi (feedback Feature #3) — không cho đổi `vehicleId`. */
export function updateServiceLog(
  accountId: string,
  id: string,
  patch: Partial<
    Pick<ServiceLog, 'partTypeId' | 'servicedAt' | 'odometerKmSnapshot' | 'cost' | 'note'>
  >,
): Promise<void> {
  assertValidServiceFields(patch);
  return writeServiceLogPatch(accountId, id, patch);
}

/** Tombstone — không xóa vật lý (nhất quán với `vehicleRepository.deleteVehicle`). */
export function deleteServiceLog(accountId: string, id: string): Promise<void> {
  return writeServiceLogPatch(accountId, id, { deletedAt: new Date().toISOString() });
}
