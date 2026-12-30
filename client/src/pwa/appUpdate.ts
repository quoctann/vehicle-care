type UpdateEnvironment = {
  getRegistration: () => Promise<ServiceWorkerRegistration | undefined>;
  reload: () => void;
};

const browser: UpdateEnvironment = {
  getRegistration: async () => navigator.serviceWorker?.getRegistration(),
  reload: () => window.location.reload(),
};

let acceptUpdate: (() => Promise<void>) | null = null;

/** Remembers the waiting update so screens other than the toast can accept it. */
export function offerAppUpdate(accept: () => Promise<void>): void {
  acceptUpdate = accept;
}

/** Accepts a waiting update, or looks for one and reloads when there is none. */
export async function requestAppUpdate(environment: UpdateEnvironment = browser): Promise<void> {
  if (acceptUpdate) return acceptUpdate();
  const registration = await environment.getRegistration();
  await registration?.update();
  // An update found here is announced by the usual consent prompt.
  if (registration?.installing || registration?.waiting) return;
  environment.reload();
}
