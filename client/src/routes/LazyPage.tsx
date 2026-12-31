import { Component, Suspense, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { PageLoadError } from './lazyPageLoader';

/** Khung cho trang tải theo nhu cầu: báo đang tải, và cho tải lại khi thiếu chunk. */
export function LazyPage({ children }: { children: ReactNode }) {
  return (
    <PageLoadBoundary>
      <Suspense fallback={<PageLoading />}>{children}</Suspense>
    </PageLoadBoundary>
  );
}

class PageLoadBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    if (error instanceof PageLoadError) return <PageLoadFailed />;
    throw error;
  }
}

function PageLoading() {
  const { t } = useTranslation();
  return (
    <div role="status" className="grid flex-1 place-items-center text-sm text-muted-foreground">
      {t('common.loadingPage')}
    </div>
  );
}

/** Thường gặp ở tab còn chạy bản cũ sau khi server đã thay chunk; tải lại sẽ lấy bản mới. */
function PageLoadFailed() {
  const { t } = useTranslation();
  return (
    <div role="alert" className="grid flex-1 place-content-center justify-items-center gap-4 p-6">
      <p className="text-center text-sm text-muted-foreground">{t('common.pageLoadFailed')}</p>
      <Button type="button" onClick={() => window.location.reload()}>
        {t('common.reloadPage')}
      </Button>
    </div>
  );
}
