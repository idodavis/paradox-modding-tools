/**
 * What a value of the frontend is kept for: every workspace, one workspace by its id, or one app
 * window by its name.
 */
export type KeptFor = "app" | { workspace: string } | { appWindow: string };

/** Returns the name in the browser's storage that a value kept for something is kept under. */
export function nameKept(keptFor: KeptFor, name: string) {
  if (keptFor === "app") {
    return `pmt.app.${name}`;
  }
  if ("workspace" in keptFor) {
    return `pmt.workspace.${keptFor.workspace}.${name}`;
  }
  return `pmt.appWindow.${keptFor.appWindow}.${name}`;
}

/**
 * Returns a value the frontend kept, or the fallback where it kept none or one that cannot be
 * read.
 */
export function readKept<Value>(keptFor: KeptFor, name: string, fallback: Value) {
  try {
    const text = localStorage.getItem(nameKept(keptFor, name));

    return text === null ? fallback : (JSON.parse(text) as Value);
  } catch {
    return fallback;
  }
}

/** Keeps a value of the frontend until it is written again, or what it is kept for is removed. */
export function writeKept(keptFor: KeptFor, name: string, value: unknown) {
  localStorage.setItem(nameKept(keptFor, name), JSON.stringify(value));
}

/**
 * Returns a storage whose values are kept as readKept's are, for a library that keeps its own, as
 * a splitter its sizes.
 */
export function makeKeptStorage(keptFor: KeptFor): Pick<Storage, "getItem" | "setItem"> {
  return {
    getItem: (name) => localStorage.getItem(nameKept(keptFor, name)),
    setItem: (name, value) => localStorage.setItem(nameKept(keptFor, name), value),
  };
}

/** Removes every value kept for a workspace or an app window, as when the workspace is removed. */
export function removeKept(keptFor: Exclude<KeptFor, "app">) {
  const start = nameKept(keptFor, "");

  for (const key of Object.keys(localStorage)) {
    if (key.startsWith(start)) {
      localStorage.removeItem(key);
    }
  }
}
