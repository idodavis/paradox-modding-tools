import { getSchema, type JSONContent } from "@tiptap/core";
import { MarkdownManager } from "@tiptap/markdown";
import type { Node } from "@tiptap/pm/model";
import { unescape } from "es-toolkit";
import { Marked, type Token } from "marked";

import { FILE_EXTENSIONS, RAW_NODE } from "@/components/RichEditor.vue";

/** One of the blocks a Markdown file is made of, as a heading, a list or a table. */
interface MarkdownBlock {
  text: string;
  /** What follows it: blank lines, and the comments and link definitions, which show nowhere. */
  tail: string;
}

/** A Markdown file cut into its blocks. */
export interface MarkdownFile {
  /** What stands before the first block, as front matter. */
  head: string;
  blocks: MarkdownBlock[];
  /** The blank lines the file ends in. */
  end: string;
}

const FRONT_MATTER = /^---\n[\s\S]*?\n---[ \t]*(?:\n|$)/;
const COMMENTS = /^(?:\s*<!--[\s\S]*?-->)+\s*$/;

// Reads Markdown as any reader does. The editor's own instance learns the editor's additions.
const reader = new Marked();
const editorMarkdown = new MarkdownManager({
  marked: new Marked() as never,
  extensions: FILE_EXTENSIONS,
});
const schema = getSchema(FILE_EXTENSIONS);

/** Cuts a file's text into its blocks, and returns with them what the rich text shows, a node for each. */
export function readBlocks(text: string): { file: MarkdownFile; content: JSONContent } {
  let head = FRONT_MATTER.exec(text)?.[0] ?? "";
  const body = text.slice(head.length).trimEnd();
  const end = text.slice(head.length + body.length);
  const blocks: MarkdownBlock[] = [];
  const tokens = reader.lexer(body);
  for (const token of tokens) {
    const last = blocks.at(-1);
    const block = token.raw.trimEnd();
    if (!isHidden(token)) blocks.push({ text: block, tail: token.raw.slice(block.length) });
    else if (last) last.tail += token.raw;
    else head += token.raw;
  }

  // The rich text of an empty file has an empty paragraph.
  if (!blocks.length) blocks.push({ text: "", tail: "" });
  const links = tokens.flatMap(({ type, raw }) => (type === "def" ? [raw] : [])).join("\n");
  const content = blocks.map((block) => parseBlock(block.text, links));

  return { file: { head, blocks, end }, content: { type: "doc", content } };
}

function isHidden({ type, raw }: Token): boolean {
  return type === "space" || type === "def" || (type === "html" && COMMENTS.test(raw));
}

/** Returns a block's node. A block that would lose something in the rich text gets one that cannot be typed in. */
function parseBlock(text: string, links: string): JSONContent {
  if (!text) return { type: "paragraph" };
  const linked = `${links}\n${text}`;
  const [node, ...others] = editorMarkdown.parse(linked).content ?? [];
  try {
    schema.nodeFromJSON(node).check();
    if (node && !others.length && draw(writeNode(node)) === draw(linked)) return node;
  } catch {
    // The rich text has no place for a part of it.
  }

  return { type: RAW_NODE, attrs: { text } };
}

/** Returns the page a reader makes of Markdown, but for its spacing. */
function draw(text: string): string {
  return reader.parse(text, { async: false }).replace(/<\/?p>|\s+/g, "");
}

/** Returns a node as Markdown, with bare links bare and no mark escaped that means nothing where it stands. */
function writeNode(node: JSONContent): string {
  const text = editorMarkdown.serialize({ type: "doc", content: [node] });
  const unmarked = unescape(text.replace(/\\([\\`*_[\]~])/g, "$1"));
  const plain = unmarked.replace(/\[([^\]\s]+)\]\(\1\)/g, "$1");

  return draw(plain) === draw(text) ? plain : text;
}

/** Returns a file as it was edited, given the nodes the rich text had for its blocks and those it has now. */
export function editBlocks(
  { head, blocks, end }: MarkdownFile,
  before: readonly Node[],
  now: readonly Node[],
): MarkdownFile {
  const start = countAlike(before, now);
  const rest = countAlike(before.slice(start).reverse(), now.slice(start).reverse());
  const old = blocks.slice(start, blocks.length - rest);
  const isPaired = before.length === now.length;
  const edited = now.slice(start, now.length - rest).map((node, position): MarkdownBlock => {
    const was = isPaired ? old[position] : undefined;
    const nodeBefore = before[start + position];
    if (was && nodeBefore?.eq(node)) return was;
    const text = writeNode(node.toJSON() as JSONContent);
    if (was?.tail && nodeBefore?.type === node.type) return { text, tail: was.tail };

    return { text, tail: text || was?.tail.trim() ? part(was?.tail) : "" };
  });
  const changed = [...blocks.slice(0, start), ...edited];
  const previous = changed[start - 1];
  if (previous?.text && (!isPaired || before[start]?.type !== now[start]?.type))
    changed[start - 1] = { ...previous, tail: part(previous.tail) };
  // What shows nowhere is not deleted with the block before it.
  const hidden = isPaired ? [] : old.map(({ tail }) => tail.trim()).filter(Boolean);
  const last = changed.at(-1);
  if (last && hidden.length)
    changed.splice(-1, 1, { ...last, tail: part([last.tail.trimEnd(), ...hidden].join("\n\n")) });

  return { head, blocks: [...changed, ...blocks.slice(blocks.length - rest)], end };
}

/** Returns how many nodes two lists have alike before the first that differs. */
function countAlike(before: readonly Node[], now: readonly Node[]): number {
  const first = now.findIndex((node, position) => !before[position]?.eq(node));

  return first < 0 ? now.length : first;
}

/** Returns what follows a block with a blank line at its end, so that the next stays a block of its own. */
function part(tail = ""): string {
  return /\n[ \t]*\n[ \t]*$/.test(tail) ? tail : `${tail.trimEnd()}\n\n`;
}

/** Returns a file's text. */
export function joinBlocks({ head, blocks, end }: MarkdownFile): string {
  const body = blocks.map(({ text, tail }) => text + tail).join("");

  return head + body.trimEnd() + end;
}
