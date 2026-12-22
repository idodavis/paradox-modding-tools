import { toMultilineTokens2 } from "monaco-editor/editor/common/services/semanticTokensProviderStyling";
import { ISemanticTokensStylingService } from "monaco-editor/editor/common/services/semanticTokensStyling";
import * as monaco from "monaco-editor/editor/editor.api";
import { StandaloneServices } from "monaco-editor/editor/standalone/browser/standaloneServices";

import { Category } from "@internal/document";
import { Format } from "@internal/files";

/**
 * The token each of Go's categories is drawn as, the boards' eleven colors of script and one of
 * yes and no's own, with the grammars' comment, string and operator: what runs alike, a definition
 * and its references alike, a parameter and a constant as a variable, an icon as a choice, and a
 * format as a comment.
 */
const CATEGORY_TOKENS: Record<Category, string> = {
  [Category.$zero]: "",
  [Category.CategoryKeyword]: "keyword",
  [Category.CategoryEffect]: "effect",
  [Category.CategoryTrigger]: "effect",
  [Category.CategoryScriptedDefinition]: "effect",
  [Category.CategoryDataCall]: "effect",
  [Category.CategoryEventTarget]: "scope",
  [Category.CategoryField]: "field",
  [Category.CategoryDefinition]: "definition",
  [Category.CategoryReference]: "definition",
  [Category.CategoryParameter]: "variable",
  [Category.CategoryConstant]: "variable",
  [Category.CategoryChoice]: "choice",
  [Category.CategoryIcon]: "choice",
  [Category.CategoryNumber]: "number",
  [Category.CategoryBoolean]: "boolean",
  [Category.CategoryFormat]: "comment",
};

/** The legend of Go's colors: the token of each number that tokensQuery gives. */
export const LEGEND: monaco.languages.SemanticTokensLegend = {
  // Go counts from the first category after none, and a Record's number keys run in order.
  tokenTypes: Object.values(CATEGORY_TOKENS).slice(1),
  tokenModifiers: [],
};

/** Each token of script and of Monaco's own languages, as the variable of themes.css it takes. */
export const TOKEN_COLORS: Record<string, string> = {
  "": "fg-1",
  keyword: "syn-keyword",
  effect: "syn-effect",
  scope: "syn-scope",
  field: "syn-field",
  definition: "syn-definition",
  type: "syn-definition",
  variable: "syn-variable",
  choice: "syn-choice",
  number: "syn-number",
  boolean: "syn-boolean",
  string: "syn-string",
  comment: "syn-comment",
  operator: "syn-operator",
  // Monaco's own names for the parts of a JSON file. A value takes the definition's color, as a
  // .mod descriptor's does.
  "string.key.json": "syn-field",
  "string.value.json": "syn-definition",
  "number.json": "syn-definition",
  "keyword.json": "syn-definition",
};

// The grammars color what needs no reading of the games: comments, quoted text, operators,
// braces, a key before its operator, a number, yes and no. Go colors every word over that where it
// reads the file.
const SCRIPT_GRAMMAR: monaco.languages.IMonarchLanguage = {
  brackets: [{ open: "{", close: "}", token: "delimiter.curly" }],
  tokenizer: {
    root: [
      [/#.*$/, "comment"],
      [/"/, "string", "@quoted"],
      [/[\w.:@$|'-]+(?=\s*(?:[!<>?]?=|[<>]))/, "field"],
      [/-?\d[\d.]*%?(?![\w:])/, "number"],
      [/\b(?:yes|no)\b/, "boolean"],
      [/[!=<>?]=|[=<>]/, "operator"],
      [/[{}]/, "@brackets"],
    ],
    quoted: [
      [/[^\\"]+/, "string"],
      [/\\./, "string"],
      [/"/, "string", "@pop"],
    ],
  },
};

// Go colors nothing in a .mod file: a value takes the definition's color, quoted or not, since a
// field beside a string would be two greens in most themes.
const DESCRIPTOR_GRAMMAR: monaco.languages.IMonarchLanguage = {
  brackets: SCRIPT_GRAMMAR.brackets,
  tokenizer: {
    root: [
      [/#.*$/, "comment"],
      [/[\w.-]+(?=\s*=)/, "field"],
      [/"[^"]*"?|[\w.*-]+/, "definition"],
      [/=/, "operator"],
      [/[{}]/, "@brackets"],
    ],
  },
};

const LOCALIZATION_GRAMMAR: monaco.languages.IMonarchLanguage = {
  tokenizer: {
    root: [
      [/#.*$/, "comment"],
      [/^\s*l_\w+:/, "field"],
      [/^(\s*)([^\s:#"]+)(:\d*)/, ["", "definition", "number"]],
      [/"/, "string", "@text"],
    ],
    // The last quote on a line closes the text, so a text may quote.
    text: [
      [/"(?=[^"]*$)/, "string", "@pop"],
      [/\\./, "string"],
      [/[^\\"]+/, "string"],
      [/./, "string"],
    ],
  },
};

const SCRIPT_WORD = /[\w.:@$-]+/;
const BRACKET_PAIRS = [
  { open: "{", close: "}" },
  { open: "[", close: "]" },
  { open: "(", close: ")" },
  { open: '"', close: '"', notIn: ["string", "comment"] },
];

/** One of PMT's own languages of the editor. */
interface ScriptLanguage {
  id: string;
  /** Its name in words, as the status bar shows it. */
  label: string;
  /** The formats of the files it is the language of. */
  formats: Format[];
  /** The endings of the files it is the language of whatever their format. */
  extensions?: string[];
  grammar: monaco.languages.IMonarchLanguage;
  /** What Monaco takes for one word, as at a double click. */
  wordRegexp: RegExp;
}

/**
 * PMT's own languages. JavaScript, TypeScript, Python, Markdown, YAML and JSON are Monaco's, which
 * it tells by a file's ending.
 */
const LANGUAGES: ScriptLanguage[] = [
  {
    id: "paradox-script",
    label: "Paradox Script",
    formats: [Format.FormatScript, Format.FormatAsset, Format.FormatFont, Format.FormatGFX],
    grammar: SCRIPT_GRAMMAR,
    wordRegexp: SCRIPT_WORD,
  },
  {
    id: "paradox-gui",
    label: "Paradox GUI",
    formats: [Format.FormatGUI],
    grammar: SCRIPT_GRAMMAR,
    wordRegexp: SCRIPT_WORD,
  },
  {
    id: "paradox-localization",
    label: "Paradox localization",
    formats: [Format.FormatLocalization],
    grammar: LOCALIZATION_GRAMMAR,
    wordRegexp: /[\w$.-]+/,
  },
  // A game's readme or info file is prose around examples of script.
  {
    id: "paradox-readme",
    label: "Game readme/info",
    formats: [Format.FormatReadme],
    grammar: SCRIPT_GRAMMAR,
    wordRegexp: SCRIPT_WORD,
  },
  // A mod's metadata.json has the same format, and is Monaco's JSON.
  {
    id: "paradox-descriptor",
    label: "Mod descriptor",
    formats: [],
    extensions: [".mod"],
    grammar: DESCRIPTOR_GRAMMAR,
    wordRegexp: SCRIPT_WORD,
  },
];

/** The ids of PMT's own languages, which Go draws the files of. */
export const SCRIPT_LANGUAGE_IDS = LANGUAGES.map((language) => language.id);

/** Makes PMT's own languages known to Monaco. Called once, before the first model is made. */
export function registerLanguages() {
  for (const { id, label, extensions, grammar, wordRegexp } of LANGUAGES) {
    monaco.languages.register({ id, aliases: [label], extensions });
    monaco.languages.setMonarchTokensProvider(id, grammar);
    monaco.languages.setLanguageConfiguration(id, {
      comments: { lineComment: "#" },
      brackets: [
        ["{", "}"],
        ["[", "]"],
        ["(", ")"],
      ],
      autoClosingPairs: BRACKET_PAIRS,
      surroundingPairs: BRACKET_PAIRS,
      colorizedBracketPairs: [
        ["{", "}"],
        ["[", "]"],
      ],
      wordPattern: wordRegexp,
    });
  }
}

/**
 * Returns the id of the language of a file of a format, and undefined where Monaco tells it by the
 * file's ending.
 */
export function findLanguage(format: Format) {
  return LANGUAGES.find((language) => language.formats.includes(format))?.id;
}

/** Returns script as HTML in the theme's colors, as its grammar alone draws it. */
export function colorizeScript(script: string) {
  return monaco.editor.colorize(script, findLanguage(Format.FormatScript) ?? "", {});
}

/** Returns a language's name in words, as "Paradox Script" or "Markdown". */
export function describeLanguage(id: string) {
  const language = monaco.languages.getLanguages().find((other) => other.id === id);

  return language?.aliases?.[0] ?? "Plain text";
}

/** Returns the color an editor draws a category's words in, as CSS, and none for no category. */
export function findCategoryColor(category: Category) {
  const token = CATEGORY_TOKENS[category];

  return token === "" ? undefined : `var(--${TOKEN_COLORS[token]})`;
}

/**
 * Sets Go's colors on a model, as tokensQuery gives them. Monaco asks a provider for colors only a
 * moment after an editor shows a model, and for the lines in view alone, so a model painted whole
 * first is shown in its colors and scrolls in them. Monaco offers no way to do it, so this reaches
 * inside it.
 */
export function paintModel(model: monaco.editor.ITextModel, numbers: number[]) {
  if (model.isDisposed()) {
    return;
  }

  const styling = StandaloneServices.get(ISemanticTokensStylingService).getStyling({
    getLegend: () => LEGEND,
  });
  const tokens = toMultilineTokens2(
    { data: Uint32Array.from(numbers) },
    styling,
    model.getLanguageId(),
  );
  // Monaco's types leave a model's own coloring out. The colors are told as not the whole
  // text's, so that Monaco goes on asking for the lines in view as the text changes.
  const painted = model as unknown as {
    tokenization: { setSemanticTokens(tokens: unknown[], isComplete: boolean): void };
  };

  painted.tokenization.setSemanticTokens(tokens, false);
}
