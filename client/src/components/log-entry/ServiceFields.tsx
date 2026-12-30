import { Check } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { PartType } from '@/domain/types';
import { PartTypeSelector } from './PartTypeSelector';

export function ServicePartField({
  partTypes,
  value,
  onChange,
  error,
}: {
  partTypes: PartType[];
  value: string | null;
  onChange: (partTypeId: string) => void;
  error: string | undefined;
}) {
  return (
    <div>
      <PartTypeSelector
        partTypes={partTypes}
        value={value}
        onChange={onChange}
        invalid={Boolean(error)}
      />
      {error ? <p className="mt-2 px-0.5 text-xs text-destructive">{error}</p> : null}
    </div>
  );
}

/** Báo trước rằng lưu lần bảo dưỡng này sẽ bắt đầu lại chu kỳ nhắc. */
export function ReminderResetNotice({ partType }: { partType: PartType | undefined }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center gap-3 rounded-2xl border border-primary/15 bg-primary/[0.04] px-4 py-3.5">
      <span className="grid size-8 shrink-0 place-items-center rounded-full bg-primary text-primary-foreground">
        <Check className="size-4" aria-hidden="true" />
      </span>
      <div>
        <p className="text-sm font-medium">
          {partType
            ? t('logEntry.resetPartReminder', { part: partType.displayName })
            : t('logEntry.resetServiceReminders')}
        </p>
        <p className="mt-0.5 text-xs text-muted-foreground">{t('logEntry.resetDescription')}</p>
      </div>
    </div>
  );
}
