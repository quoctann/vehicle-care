import { useLiveQuery } from 'dexie-react-hooks';
import { getLogEntry, type LogEntryRecord } from '@/data/queries/logEntryQueries';

/** undefined khi đang đọc, null khi không có mục ghi để sửa. */
export function useLogEntry(
  accountId: string | undefined,
  vehicleId: string | undefined,
  kind: LogEntryRecord['kind'] | undefined,
  entryId: string | undefined,
): LogEntryRecord | null | undefined {
  return useLiveQuery(
    () =>
      accountId && vehicleId && kind && entryId
        ? getLogEntry(accountId, vehicleId, kind, entryId)
        : Promise.resolve(null),
    [accountId, vehicleId, kind, entryId],
  );
}
