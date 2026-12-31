import { lazy, type ComponentType } from 'react';

/** Không tải được mã của trang, khác với lỗi xảy ra bên trong trang. */
export class PageLoadError extends Error {
  constructor(cause: unknown) {
    super('Could not load the code of this page', { cause });
    this.name = 'PageLoadError';
  }
}

/** Tách một trang thành chunk riêng. Hiển thị `Page` bên trong `LazyPage`. */
export function lazyPage(load: () => Promise<ComponentType>) {
  let pending: Promise<{ default: ComponentType }> | null = null;
  const loadOnce = () =>
    (pending ??= load().then(
      (Page) => ({ default: Page }),
      (cause: unknown) => {
        pending = null; // Preload lỗi không được làm hỏng lần mở trang sau đó.
        throw new PageLoadError(cause);
      },
    ));
  return {
    Page: lazy(loadOnce),
    /** Tải trước; lỗi được bỏ qua vì lần mở trang sẽ tự thử lại. */
    preload: () =>
      loadOnce().then(
        () => undefined,
        () => undefined,
      ),
  };
}
