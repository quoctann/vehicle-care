import { lazyPage } from './lazyPageLoader';

/** Tách riêng vì form ghi log là nơi duy nhất cần polyfill Temporal (~160 kB). */
export const logEntryPage = lazyPage(() =>
  import('@/pages/LogEntryPage').then((module) => module.LogEntryPage),
);
