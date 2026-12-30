import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { formatNumber } from '@/lib/formatters';

/** KM thấp hơn hiện tại vẫn lưu được, nhưng người dùng phải xác nhận. */
export function LowerOdometerDialog({
  open,
  onOpenChange,
  onConfirm,
  currentOdometerKm,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: () => void;
  currentOdometerKm: number | null;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('logEntry.lowerTitle')}</DialogTitle>
          <DialogDescription>
            {t('logEntry.lowerDescription', { value: formatNumber(currentOdometerKm ?? 0) })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('logEntry.review')}
          </Button>
          <Button type="button" onClick={onConfirm}>
            {t('logEntry.saveAnyway')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
