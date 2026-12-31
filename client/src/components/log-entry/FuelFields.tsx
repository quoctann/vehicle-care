import { useTranslation } from 'react-i18next';
import { Switch } from '@/components/ui/switch';

export function FullTankField({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center gap-3 rounded-2xl border border-border-subtle bg-card px-4 py-3.5">
      <div className="min-w-0 flex-1">
        <label htmlFor="full-tank" className="text-sm font-medium">
          {t('logEntry.fullTank')}
        </label>
        <p className="mt-0.5 text-xs text-muted-foreground">{t('logEntry.fullTankDescription')}</p>
      </div>
      <Switch id="full-tank" checked={checked} onCheckedChange={onChange} />
    </div>
  );
}
