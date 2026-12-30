import { generateId } from '@/lib/uuid';
import { isValidLiters, isValidNote, validateOdometerReading } from '@/domain/validation';
import type { FuelLog, OdometerLog } from '@/domain/types';
import { db } from '../db';
import { enqueueEntity, patchEntity } from './entityWrites';
import { assertVehicleOwned } from './ownership';
import { isValidCost } from '@/domain/cost';

function assertValidFuelFields(
  fields: Partial<Pick<FuelLog, 'recordedAt' | 'liters' | 'cost' | 'note'>>,
): void {
  if (!isValidNote(fields.note)) throw new Error('Note must not exceed 2000 UTF-8 bytes.');
  if (fields.liters != null && !isValidLiters(fields.liters))
    throw new Error('Fuel amount must be greater than 0 and at most 9999.99.');
  if (fields.cost != null && !isValidCost(fields.cost))
    throw new Error('Fuel cost must be between 0 and 99999999.99 with at most two decimals.');
  if (fields.recordedAt && Number.isNaN(Date.parse(fields.recordedAt)))
    throw new Error('Recorded time is invalid.');
}

/**
 * B4: 1 lần đổ xăng KHÔNG bắt buộc nhập KM; nếu có, `FuelLog`+`OdometerLog` phải
 * tạo cùng 1 local transaction (atomically) với UUID ổn định — cả 2 record + 2
 * outbox mutation nằm trong CÙNG `db.transaction`.
 */
export async function addFuelLog(input: {
  accountId: string;
  vehicleId: string;
  recordedAt?: string;
  liters: number | null;
  cost: number | null;
  note: string | null;
  odometerKm: number | null;
  isFullTank: boolean;
}): Promise<{ fuelLog: FuelLog; odometerLog: OdometerLog | null }> {
  assertValidFuelFields(input);
  if (input.odometerKm != null) {
    const validation = validateOdometerReading(input.odometerKm, null);
    if (!validation.valid) throw new Error(`Invalid odometer reading: ${validation.error}`);
  }

  const now = new Date().toISOString();
  const recordedAt = input.recordedAt ?? now;

  let odometerLog: OdometerLog | null = null;
  if (input.odometerKm != null) {
    odometerLog = {
      id: generateId(),
      accountId: input.accountId,
      vehicleId: input.vehicleId,
      odometerKm: input.odometerKm,
      recordedAt,
      note: null,
      source: 'fuel',
      createdAtClient: now,
      serverSyncedAt: null,
      serverSeq: null,
    };
  }

  const fuelLog: FuelLog = {
    id: generateId(),
    accountId: input.accountId,
    vehicleId: input.vehicleId,
    recordedAt,
    liters: input.liters,
    cost: input.cost,
    note: input.note,
    odometerLogId: odometerLog?.id ?? null,
    isFullTank: input.isFullTank,
    deletedAt: null,
    createdAtClient: now,
    serverSyncedAt: null,
    serverSeq: null,
  };

  await db.transaction(
    'rw',
    [db.vehicles, db.fuelLogs, db.odometerLogs, db.outbox, db.syncMeta],
    async () => {
      await assertVehicleOwned(input.accountId, input.vehicleId);
      if (odometerLog) {
        await db.odometerLogs.add(odometerLog);
        await enqueueEntity('odometer_log', 'create', odometerLog);
      }
      await db.fuelLogs.add(fuelLog);
      await enqueueEntity('fuel_log', 'create', fuelLog);
    },
  );

  return { fuelLog, odometerLog };
}

/** Sửa 1 lần đổ xăng đã ghi (feedback Feature #3) — không cho đổi `vehicleId`. */
export function updateFuelLog(
  accountId: string,
  id: string,
  patch: Partial<Pick<FuelLog, 'recordedAt' | 'liters' | 'cost' | 'note' | 'isFullTank'>>,
): Promise<void> {
  assertValidFuelFields(patch);
  return patchEntity('fuel_log', accountId, id, patch);
}

/** Tombstone — không xóa vật lý (nhất quán với `vehicleRepository.deleteVehicle`). */
export function deleteFuelLog(accountId: string, id: string): Promise<void> {
  return patchEntity('fuel_log', accountId, id, { deletedAt: new Date().toISOString() });
}
