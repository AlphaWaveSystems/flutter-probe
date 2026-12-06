/** What the window shows when a connection was made to an agent of another version. Every way of connecting ends in Studio's `connection:changed` event with the
 *  status, so the warning is shown in that one place and a new way of connecting cannot miss it. Nothing but a connected status with a warning shows anything: a
 *  disconnect, a status without a warning and a status with an empty one show nothing. */
export interface VersionStatus {
  connected: boolean;
  versionWarning?: string;
}

export function versionWarningToast(status: VersionStatus | null | undefined): { message: string; durationMs: number } | null {
  if (!status || !status.connected || !status.versionWarning) return null;
  return { message: status.versionWarning, durationMs: 15000 };
}
