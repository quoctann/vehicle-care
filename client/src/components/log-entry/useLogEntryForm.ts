import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import type { LogEntryRecord } from '@/data/queries/logEntryQueries';
import type { PartType } from '@/domain/types';
import { validateOdometerReading } from '@/domain/validation';
import { useSessionStore } from '@/stores/useSessionStore';
import type { LogEntryType } from './EntryTypeSelector';
import {
  createLogEntryDraft,
  displayedOdometer,
  validateLogEntry,
  type LogEntryClock,
  type LogEntryDraft,
  type LogEntryErrors,
  type LogEntryValues,
} from './logEntryDraft';
import { saveFuelEntry, saveServiceEntry } from './saveLogEntry';

type Options = {
  accountId: string;
  vehicleId: string;
  currentOdometerKm: number | null;
  partTypes: PartType[];
  editing: LogEntryRecord | null;
  onSaved: () => void;
};

/** State và luồng lưu của form ghi log: kiểm tra → hỏi lại nếu KM thấp hơn → lưu. */
export function useLogEntryForm({
  accountId,
  vehicleId,
  currentOdometerKm,
  partTypes,
  editing,
  onSaved,
}: Options) {
  const { t } = useTranslation();
  const accountTimezone = useSessionStore((state) => state.account?.timezone ?? 'UTC');
  // A session timezone change must not reinterpret this form's existing wallclock or discard edits.
  const [clock] = useState<LogEntryClock>(() => ({
    originalTimestamp:
      editing?.kind === 'fuel'
        ? editing.log.recordedAt
        : (editing?.log.servicedAt ?? new Date().toISOString()),
    timezone: accountTimezone,
  }));
  const [draft, setDraft] = useState<LogEntryDraft>(() => createLogEntryDraft(editing, clock));
  const [errors, setErrors] = useState<LogEntryErrors>({});
  const [submitting, setSubmitting] = useState(false);
  const [confirmingLowerOdometer, setConfirmingLowerOdometer] = useState(false);
  const odometerInput = editing ? null : displayedOdometer(draft, currentOdometerKm);

  function update(changes: Partial<LogEntryDraft>) {
    setDraft((current) => ({ ...current, ...changes }));
  }

  function changeType(entryType: LogEntryType) {
    setErrors({});
    const onlyPartTypeId = partTypes.length === 1 ? partTypes[0].id : null;
    update({
      entryType,
      ...(entryType === 'service' ? { partTypeId: draft.partTypeId ?? onlyPartTypeId } : {}),
    });
  }

  async function submit(lowerOdometerConfirmed = false) {
    const { errors: nextErrors, values } = validateLogEntry(draft, odometerInput, clock);
    setErrors(nextErrors);
    if (!values) return;
    if (!lowerOdometerConfirmed && isLowerThanCurrent(values)) {
      setConfirmingLowerOdometer(true);
      return;
    }
    await save(values);
  }

  function isLowerThanCurrent({ odometerKm }: LogEntryValues): boolean {
    if (odometerKm == null) return false;
    const result = validateOdometerReading(odometerKm, currentOdometerKm);
    return result.valid && result.warning === 'lower_than_current';
  }

  async function save(values: LogEntryValues) {
    setSubmitting(true);
    try {
      const scope = { accountId, vehicleId };
      if (draft.entryType === 'fuel') {
        await saveFuelEntry(scope, values, editing);
        toast.success(t('logEntry.fuelSaved'));
      } else {
        await saveServiceEntry(scope, values, editing);
        toast.success(t('logEntry.serviceSaved'));
      }
      onSaved();
    } catch {
      toast.error(t('logEntry.saveFailed'));
      setSubmitting(false);
    }
  }

  return {
    draft,
    update,
    changeType,
    /** null khi form không có ô KM. */
    odometerInput,
    timezone: clock.timezone,
    errors,
    submitting,
    submit,
    lowerOdometerPrompt: {
      open: confirmingLowerOdometer,
      onOpenChange: setConfirmingLowerOdometer,
      onConfirm: () => {
        setConfirmingLowerOdometer(false);
        void submit(true);
      },
    },
  };
}
