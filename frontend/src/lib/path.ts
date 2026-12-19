/** Returns a path's last part, as a folder's or a file's name, and the path of what holds it. */
export function splitPath(path: string) {
  const end = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));

  return { parent: path.slice(0, Math.max(end, 0)), name: path.slice(end + 1) };
}
