import type { Uri } from "monaco-editor/editor/editor.api";

/**
 * Returns the path that a file's address in Monaco was made from. Monaco's own fsPath writes a
 * drive's letter small, which is no path the app knows the file by.
 */
export function toFilePath({ path, fsPath }: Uri) {
  return /^\/[A-Za-z]:/.test(path) ? `${path.charAt(1)}${fsPath.slice(1)}` : fsPath;
}

/** Returns a path's last part, as a folder's or a file's name, and the path of what holds it. */
export function splitPath(path: string) {
  const end = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));

  return { parent: path.slice(0, Math.max(end, 0)), name: path.slice(end + 1) };
}

/**
 * Returns the path of a name or of a relative path in a folder, written with the separator the
 * folder's path has.
 */
export function joinPath(folder: string, relativePath: string) {
  const separator = folder.includes("\\") ? "\\" : "/";

  return `${folder}${separator}${relativePath.replaceAll("/", separator)}`;
}

/**
 * Returns the names from a folder down to a path within it, none for the folder itself, and
 * undefined where the path is not within the folder. Paths are compared as Windows does.
 */
export function listNamesWithin(folder: string, path: string) {
  const [foldedFolder, foldedPath] = [folder, path].map((written) =>
    written.replaceAll("\\", "/").toLowerCase(),
  );
  if (foldedPath === foldedFolder) {
    return [];
  }

  return foldedPath?.startsWith(`${foldedFolder}/`)
    ? path.slice(folder.length + 1).split(/[\\/]/)
    : undefined;
}

/**
 * Returns the first of the roots that holds a path, with its position among them and the names
 * from it down to the path, and undefined where none holds it.
 */
export function findRootOf<Held extends { folder: string }>(roots: Held[], path: string) {
  for (const [position, root] of roots.entries()) {
    const names = listNamesWithin(root.folder, path);
    if (names !== undefined) {
      return { root, position, names };
    }
  }

  return undefined;
}
