import type { Range } from "@internal/jomini";

/** A stretch of a text, and whether a search fits it. */
interface TextPiece {
  text: string;
  isMatched: boolean;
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
