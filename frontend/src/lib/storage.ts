/**
 * Returns the key the browser keeps a value of a workspace under. Without a name, returns what all
 * keys of the workspace begin with. A key is read with `writeDefaults: false`, or a second app
 * window writes back what was deleted.
 */
export function workspaceKey(workspaceId: string, name = ""): string {
  return `pmt.workspace.${workspaceId}.${name}`;
}

/** Deletes what the browser keeps under keys with a beginning, but for the given ends. */
export function deleteStored(beginning: string, keep: string[] = []): void {
  for (const key of Object.keys(localStorage)) {
    // A splitter puts "reka:" before the key it is given.
    const name = key.replace(/^reka:/, "");
    if (name.startsWith(beginning) && !keep.includes(name.slice(beginning.length)))
      localStorage.removeItem(key);
  }
}
