/**
 * Returns where a text stands in what an element shows, whatever its case, in the order it is
 * read. A stretch that runs across two elements is not found.
 */
export function findText(root: Node, sought: string) {
  const found: Range[] = [];
  const wanted = sought.toLowerCase();
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);

  for (let node = walker.nextNode(); node !== null && wanted !== ""; node = walker.nextNode()) {
    const text = (node.textContent ?? "").toLowerCase();

    for (let start = text.indexOf(wanted); start >= 0; start = text.indexOf(wanted, start + 1)) {
      const range = new Range();
      range.setStart(node, start);
      range.setEnd(node, start + wanted.length);
      found.push(range);
    }
  }

  return found;
}
