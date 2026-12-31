import type { FormEvent } from 'react';
import { LoaderCircle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { SyncStatusBadge } from '@/components/layout/SyncStatusBadge';
import type { LogEntryRecord } from '@/data/queries/logEntryQueries';
import type { PartType } from '@/domain/types';
import { EntryTypeSelector } from './EntryTypeSelector';
import { FullTankField } from './FuelFields';
import { LogEntryDetailsCard } from './LogEntryDetailsCard';
import { LowerOdometerDialog } from './LowerOdometerDialog';
import { OdometerInputCard } from './OdometerInputCard';
import { ReminderResetNotice, ServicePartField } from './ServiceFields';
import { useLogEntryForm } from './useLogEntryForm';

type LogEntryFormProps = {
  accountId: string;
  vehicleId: string;
  currentOdometerKm: number | null;
  partTypes: PartType[];
  editingEntry?: LogEntryRecord | null;
  onCancel: () => void;
  onSaved: () => void;
};

export function LogEntryForm({
  accountId,
  vehicleId,
  currentOdometerKm,
  partTypes,
  editingEntry = null,
  onCancel,
  onSaved,
}: LogEntryFormProps) {
  const { t } = useTranslation();
  const form = useLogEntryForm({
    accountId,
    vehicleId,
    currentOdometerKm,
    partTypes,
    editing: editingEntry,
    onSaved,
  });
  const { draft, submitting } = form;
  const isEditing = editingEntry != null;
  const isService = draft.entryType === 'service';
  const canSave = !submitting && !(isService && partTypes.length === 0);
  const errorText = Object.fromEntries(
    Object.entries(form.errors).map(([field, key]) => [field, t(key)]),
  );

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void form.submit();
  }

  return (
    <>
      {/* Form sở hữu cuộn dọc; ngăn cử chỉ vượt biên làm di chuyển document và
          bottom tab bar trên Android. */}
      <form
        onSubmit={handleSubmit}
        className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-y-none"
      >
        <header className="sticky top-0 z-10 border-b border-border-subtle bg-background/95 px-4 py-3 backdrop-blur sm:px-6">
          <div className="mx-auto flex max-w-2xl items-center justify-between">
            <Button
              type="button"
              variant="ghost"
              onClick={onCancel}
              disabled={submitting}
              className="-ml-2 text-muted-foreground"
            >
              {t('common.cancel')}
            </Button>
            <h1 className="text-[15px] font-semibold tracking-tight">
              {isEditing ? t('logEntry.editTitle') : t('logEntry.title')}
            </h1>
            <Button
              type="submit"
              variant="ghost"
              disabled={!canSave}
              className="-mr-2 text-primary hover:text-primary"
            >
              {t('common.save')}
            </Button>
          </div>
        </header>

        <main className="mx-auto flex w-full max-w-2xl flex-1 flex-col gap-4 px-4 py-5 sm:px-6 sm:py-7">
          <div className="flex justify-end">
            <SyncStatusBadge />
          </div>

          {isEditing ? null : (
            <EntryTypeSelector value={draft.entryType} onChange={form.changeType} />
          )}

          {isService ? (
            <ServicePartField
              partTypes={partTypes}
              value={draft.partTypeId}
              onChange={(partTypeId) => form.update({ partTypeId })}
              error={errorText.partTypeId}
            />
          ) : null}

          {form.odometerInput == null ? null : (
            <OdometerInputCard
              value={form.odometerInput}
              currentOdometerKm={currentOdometerKm}
              error={errorText.odometerKm}
              onChange={(odometerKm) => form.update({ odometerKm })}
            />
          )}

          <LogEntryDetailsCard
            timezone={form.timezone}
            entryType={draft.entryType}
            occurredAt={draft.occurredAt}
            liters={draft.liters}
            cost={draft.cost}
            note={draft.note}
            errors={errorText}
            onOccurredAtChange={(occurredAt) => form.update({ occurredAt })}
            onLitersChange={(liters) => form.update({ liters })}
            onCostChange={(cost) => form.update({ cost })}
            onNoteChange={(note) => form.update({ note })}
          />

          {isService ? null : (
            <FullTankField
              checked={draft.isFullTank}
              onChange={(isFullTank) => form.update({ isFullTank })}
            />
          )}
          {isService && !isEditing ? (
            <ReminderResetNotice
              partType={partTypes.find((partType) => partType.id === draft.partTypeId)}
            />
          ) : null}
        </main>

        <footer className="sticky bottom-0 border-t border-border-subtle bg-background/95 px-4 py-3 backdrop-blur sm:px-6 sm:py-4">
          <Button
            type="submit"
            disabled={!canSave}
            className="mx-auto h-12 w-full max-w-2xl rounded-xl bg-primary font-display text-sm text-primary-foreground hover:bg-primary/90"
          >
            {submitting ? (
              <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
            ) : null}
            {submitting
              ? t('common.saving')
              : isEditing
                ? t('common.save')
                : t('logEntry.saveEntry')}
          </Button>
        </footer>
      </form>

      <LowerOdometerDialog {...form.lowerOdometerPrompt} currentOdometerKm={currentOdometerKm} />
    </>
  );
}
