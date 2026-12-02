// Session-only fallback until the native encrypted storage adapter is verified.
// Private drafts are never persisted as plaintext on disk.
const drafts = new Map<string, string>();
export async function getItemAsync(key: string): Promise<string | null> {
  return drafts.get(key) ?? null;
}
export async function setItemAsync(key: string, value: string): Promise<void> {
  drafts.set(key, value);
}
export async function deleteItemAsync(key: string): Promise<void> {
  drafts.delete(key);
}
export function clearDrafts(): void {drafts.clear();}
