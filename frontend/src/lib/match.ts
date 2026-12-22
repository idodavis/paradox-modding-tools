import type { Range } from "@internal/jomini";

/** A stretch of a text, and whether a search fits it. */
interface TextPiece {
  text: string;
  isMatched: boolean;
}

/**
 * How long typing rests, in milliseconds, before what follows the typed text is asked of Go again:
 * what fits a find, the findings and a search of a changed text.
 */
export const TYPING_REST = 300;

/**
 * Returns the ranges Go matched in a text of one line as they stand in its end, which begins after
 * so many of its characters: a file's name at the end of its relative path. A count below zero
 * gives them as they stand in a longer text, which has that many characters before this one.
 */
export function shiftRanges(ranges: Range[], before: number) {
  return ranges
    .filter((range) => range.endColumn - 1 > before)
    .map((range) => ({
      ...range,
      startColumn: Math.max(range.startColumn - before, 1),
      endColumn: range.endColumn - before,
    }));
}

/** Returns a text of one line cut at the ranges Go matched in it, which come in order. */
export function splitMatched(text: string, ranges: Range[]) {
  const pieces: TextPiece[] = [];
  let end = 0;

  for (const range of ranges) {
    pieces.push(
      { text: text.slice(end, range.startColumn - 1), isMatched: false },
      { text: text.slice(range.startColumn - 1, range.endColumn - 1), isMatched: true },
    );
    end = range.endColumn - 1;
  }
  pieces.push({ text: text.slice(end), isMatched: false });

  return pieces.filter((piece) => piece.text !== "");
}
