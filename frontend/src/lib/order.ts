/** Holds an item that stands elsewhere in another order. Places are counted from 1. */
export interface Moved {
  id: string;
  from: number;
  to: number;
}

/** Returns the items whose place differs between two orders of the same ids, in the second's order. */
export function listMoved(before: readonly string[], after: readonly string[]): Moved[] {
  return after
    .map((id, index) => ({ id, from: before.indexOf(id) + 1, to: index + 1 }))
    .filter(({ from, to }) => from !== to);
}
