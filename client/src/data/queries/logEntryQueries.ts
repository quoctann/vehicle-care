import type { FuelLog, ServiceLog } from '@/domain/types';
import { db } from '../db';

/** Một mục ghi đã lưu; `kind` quyết định loại form và không đổi được khi sửa. */
export type LogEntryRecord = { kind: 'fuel'; log: FuelLog } | { kind: 'service'; log: ServiceLog };

/** Mục ghi để sửa, hoặc null nếu không thuộc account và xe này. */
export async function getLogEntry(
  accountId: string,
  vehicleId: string,
  kind: LogEntryRecord['kind'],
  id: string,
): Promise<LogEntryRecord | null> {
  const isOwn = (log: FuelLog | ServiceLog) =>
    log.accountId === accountId && log.vehicleId === vehicleId;
  if (kind === 'fuel') {
    const log = await db.fuelLogs.get(id);
    return log && isOwn(log) ? { kind, log } : null;
  }
  const log = await db.serviceLogs.get(id);
  return log && isOwn(log) ? { kind, log } : null;
}
