import { escape } from "es-toolkit";
import { TokenizationRegistry } from "monaco-editor/editor/common/languages";
import { toMultilineTokens2 } from "monaco-editor/editor/common/services/semanticTokensProviderStyling";
import { ISemanticTokensStylingService } from "monaco-editor/editor/common/services/semanticTokensStyling";
import { editor, type IDisposable } from "monaco-editor/editor/editor.api";
import { StandaloneServices } from "monaco-editor/editor/standalone/browser/standaloneServices";

import { Category } from "@internal/engine/lang/models";
import type { Legend } from "@services/editor/models";

/**
 * Names the `--syn-<name>` theme variable that colors each token type which Go or an editor grammar
 * gives.
 */
export const SYNTAX: Readonly<Record<string, string>> = {
  comment: "comment",
  string: "string",
  number: "number",
  icon: "number",
  operator: "operator",
  format: "comment",
  [Category.CategoryLead]: "keyword",
  [Category.CategoryConditional]: "keyword",
  [Category.CategoryLogic]: "keyword",
  [Category.CategoryControlFlow]: "keyword",
  [Category.CategoryFormulaStep]: "keyword",
  [Category.CategoryIterator]: "keyword",
  [Category.CategoryEffect]: "command",
  [Category.CategoryTrigger]: "command",
  [Category.CategoryEventTarget]: "link",
  [Category.CategoryField]: "field",
  [Category.CategoryArgument]: "field",
  [Category.CategoryModifier]: "field",
  [Category.CategoryValue]: "number",
  [Category.CategoryDefinition]: "name",
  [Category.CategoryReference]: "reference",
  [Category.CategoryParameter]: "macro",
  [Category.CategoryConstant]: "macro",
  [Category.CategoryExpression]: "macro",
  [Category.CategoryScripted]: "call",
  [Category.CategoryDataCall]: "call",
  // Monaco's own names for the parts of a JSON file. A value takes the reference color, as a .mod
  // descriptor's does.
  "string.key.json": "field",
  "string.value.json": "reference",
  "number.json": "reference",
  "keyword.json": "reference",
};

/** Go's semantic tokens of a text, with the legend they are written in. */
export interface Colors {
  legend: Legend;
  tokens: number[] | null;
}

/** The part of a text model that colors it, which Monaco's types leave out. */
interface Tokenization {
  setSemanticTokens(tokens: unknown[], isComplete: boolean): void;
  forceTokenization(line: number): void;
  getLineTokens(line: number): {
    sliceAndInflate(start: number, end: number, delta: number): LineTokens;
  };
}

interface LineTokens {
  getCount(): number;
  getTokenText(index: number): string;
  getClassName(index: number): string;
}

/**
 * Sets Go's colors on a text model. Monaco asks a provider for colors only a moment after an editor
 * shows a model, so a model painted first is drawn in its colors.
 * @param isComplete Whether the colors are the whole text's. Monaco then asks no provider.
 */
export function paintModel(
  textModel: editor.ITextModel,
  { legend, tokens }: Colors,
  isComplete: boolean,
): void {
  if (textModel.isDisposed()) return;
  const provider = {
    getLegend: () => ({
      tokenTypes: legend.tokenTypes ?? [],
      tokenModifiers: legend.tokenModifiers ?? [],
    }),
  };
  const styling = StandaloneServices.get(ISemanticTokensStylingService).getStyling(provider);
  const data = Uint32Array.from(tokens ?? []);
  tokenizationOf(textModel).setSemanticTokens(
    toMultilineTokens2({ data }, styling, textModel.getLanguageId()),
    isComplete,
  );
}

/**
 * Returns the HTML of a text in the colors an editor would draw it in.
 * @param indent How many columns to leave out at the start of each line.
 */
export function paintText(text: string, indent: number, language: string, colors: Colors): string {
  const textModel = editor.createModel(text, language);
  paintModel(textModel, colors, true);
  const tokenization = tokenizationOf(textModel);
  tokenization.forceTokenization(textModel.getLineCount());
  const lines = textModel.getLinesContent().map((line, row) => {
    const tokens = tokenization.getLineTokens(row + 1).sliceAndInflate(indent, line.length, 0);

    return Array.from({ length: tokens.getCount() }, (_token, index) => {
      const piece = escape(tokens.getTokenText(index));

      return piece.trim() ? `<span class="${tokens.getClassName(index)}">${piece}</span>` : piece;
    }).join("");
  });
  textModel.dispose();

  return lines.join("\n");
}

/**
 * Calls back with the ids of the languages whose grammar Monaco has just loaded, which it does at
 * the first text in one of its own.
 */
export function onGrammarLoaded(listener: (languages: string[]) => void): IDisposable {
  return TokenizationRegistry.onDidChange(({ changedLanguages, changedColorMap }) => {
    if (!changedColorMap) listener(changedLanguages);
  });
}

function tokenizationOf(textModel: editor.ITextModel): Tokenization {
  return (textModel as unknown as { tokenization: Tokenization }).tokenization;
}
