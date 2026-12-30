import type { LogEntryRecord } from '@/data/queries/logEntryQueries';
import { isValidCost } from '@/domain/cost';
import {
  isValidLiters,
  isValidNote,
  parseOptionalNumber,
  validateOdometerReading,
} from '@/domain/validation';
import { resolveLogEntryTimestamp, toLocalDateTimeInput } from '@/lib/logEntryDate';
import type { LogEntryType } from './EntryTypeSelector';

/** Nội dung form đúng như người dùng nhập; chưa parse. */
export type LogEntryDraft = {
  entryType: LogEntryType;
  occurredAt: string;
  cost: string;
  note: string;
  /** null = chưa đụng vào, form tự gợi ý KM hiện tại cho lần bảo dưỡng. */
  odometerKm: string | null;
  liters: string;
  isFullTank: boolean;
  partTypeId: string | null;
};

/** Mốc giờ gốc và timezone lúc mở form, cố định cho tới khi đóng. */
export type LogEntryClock = { originalTimestamp: string; timezone: string };

/** Lỗi theo field, giá trị là key i18n. */
export type LogEntryErrors = Partial<Record<keyof LogEntryDraft, string>>;

/** Giá trị đã parse của một draft hợp lệ. */
export type LogEntryValues = {
  occurredAt: string;
  cost: number | null;
  note: string | null;
  odometerKm: number | null;
  liters: number | null;
  isFullTank: boolean;
  partTypeId: string | null;
};

export function createLogEntryDraft(
  editing: LogEntryRecord | null,
  clock: LogEntryClock,
): LogEntryDraft {
  const fuel = editing?.kind === 'fuel' ? editing.log : null;
  const service = editing?.kind === 'service' ? editing.log : null;
  return {
    entryType: editing?.kind ?? 'fuel',
    occurredAt: toLocalDateTimeInput(new Date(clock.originalTimestamp), clock.timezone),
    cost: numberInput(editing?.log.cost),
    note: editing?.log.note ?? '',
    odometerKm: null,
    liters: numberInput(fuel?.liters),
    isFullTank: fuel?.isFullTank ?? false,
    partTypeId: service?.partTypeId ?? null,
  };
}

/** KM hiển thị trong ô nhập của một mục ghi mới. */
export function displayedOdometer(draft: LogEntryDraft, currentOdometerKm: number | null): string {
  if (draft.odometerKm != null) return draft.odometerKm;
  return draft.entryType === 'service' ? numberInput(currentOdometerKm) : '';
}

/**
 * Kiểm tra mọi field cùng lúc. `odometerKm` là nội dung ô KM, hoặc null khi form
 * không có ô này (đang sửa).
 */
export function validateLogEntry(
  draft: LogEntryDraft,
  odometerKm: string | null,
  clock: LogEntryClock,
): { errors: LogEntryErrors; values: LogEntryValues | null } {
  const errors: LogEntryErrors = {};
  const values: LogEntryValues = {
    occurredAt: clock.originalTimestamp,
    cost: parseOptionalNumber(draft.cost),
    note: draft.note.trim() || null,
    odometerKm: odometerKm == null ? null : parseOptionalNumber(odometerKm),
    liters: parseOptionalNumber(draft.liters),
    isFullTank: draft.isFullTank,
    partTypeId: draft.partTypeId,
  };

  try {
    values.occurredAt = resolveLogEntryTimestamp(
      draft.occurredAt,
      clock.originalTimestamp,
      clock.timezone,
    );
  } catch {
    errors.occurredAt = 'logEntry.invalidDate';
  }
  if (values.odometerKm != null) {
    if (!Number.isFinite(values.odometerKm)) errors.odometerKm = 'logEntry.invalidOdometer';
    else if (!validateOdometerReading(values.odometerKm, null).valid)
      errors.odometerKm = 'logEntry.odometerRange';
  }
  if (values.cost != null && !isValidCost(values.cost)) errors.cost = 'logEntry.invalidCost';
  if (!isValidNote(values.note)) errors.note = 'logEntry.noteTooLong';

  if (draft.entryType === 'fuel') {
    if (values.liters != null && !isValidLiters(values.liters))
      errors.liters = 'logEntry.invalidLiters';
  } else if (!values.partTypeId) {
    errors.partTypeId = 'logEntry.choosePart';
  }

  return { errors, values: Object.keys(errors).length === 0 ? values : null };
}

function numberInput(value: number | null | undefined): string {
  return value == null ? '' : String(value);
}
