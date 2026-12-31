/**
 * The server sent data this build cannot store, normally because a newer app
 * version introduced it. Skipping it would move the cursor past data that a
 * later update could then never download, so the pull must stop instead.
 */
export class SyncUpdateRequiredError extends Error {
  readonly code = 'sync_update_required';
  constructor(entityType: unknown) {
    super(`Unsupported sync entity type: ${String(entityType)}`);
    this.name = 'SyncUpdateRequiredError';
  }
}
