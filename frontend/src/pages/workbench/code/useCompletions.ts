import * as monaco from "monaco-editor/editor/editor.api";
import { onScopeDispose } from "vue";

import { useSettings } from "@/app/useSettings";
import { SCRIPT_LANGUAGE_IDS } from "@/lib/syntax";
import { completionsQuery, signatureQuery } from "@/queries/editor";
import { toFileAddress } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { SettingKey } from "@services/app";
import type { Completion } from "@services/editor";

/** A row of Monaco's completion list, kept with the path on disk of the image it names. */
interface ListedCompletion extends monaco.languages.CompletionItem {
  image?: string;
}

/** The widest a completion's picture is drawn, in pixels. */
const PICTURE_WIDTH = 96;

const SHOW_DETAILS_ACTION = "pmt.showCompletionDetails";

const SUGGEST_AGAIN = { id: "editor.action.triggerSuggest", title: "" };

/**
 * Has the editors of this app window offer what may be written at the caret of an open file of
 * script, from now on: the completion list, the grey text ahead of the caret and the signature
 * help.
 */
export function useCompletions() {
  const modelsStore = useModelsStore();
  const { readSetting } = useSettings();

  function askCompletions(model: monaco.editor.ITextModel, position: monaco.Position) {
    return modelsStore.askModel(model, (text) =>
      completionsQuery({ ...text, line: position.lineNumber, column: position.column }),
    );
  }

  const registered = [
    // Monaco opens the details beside its list only when asked, and a picture is shown there.
    monaco.editor.addEditorAction({
      id: SHOW_DETAILS_ACTION,
      label: "Show the details beside the completion list",
      precondition: "suggestWidgetVisible && !suggestWidgetDetailsVisible",
      run: (editor) => editor.trigger("pmt", "toggleSuggestionDetails", null),
    }),
    monaco.languages.registerCompletionItemProvider(SCRIPT_LANGUAGE_IDS, {
      triggerCharacters: [".", "@", "$", ":", "["],
      async provideCompletionItems(model, position) {
        const list = await askCompletions(model, position);
        if (!list) {
          return { suggestions: [] };
        }

        const { startLineNumber, startColumn } = list.range;
        const isQuoted =
          startColumn > 1 && model.getLineContent(startLineNumber).charAt(startColumn - 2) === '"';

        return {
          // Monaco asks again as typing narrows a list that Go trimmed.
          incomplete: list.isTrimmed,
          suggestions: list.completions.map((completion, place): ListedCompletion => ({
            label: completion.name,
            // Monaco shows it on the picked row alone, and at the head of the details.
            detail: completion.label,
            kind: monaco.languages.CompletionItemKind.Text,
            documentation: completion.sentence,
            sortText: String(place).padStart(4, "0"),
            range: list.range,
            image: completion.image,
            ...writeCompletion(completion, isQuoted),
          })),
        };
      },
      async resolveCompletionItem(item: ListedCompletion) {
        const picture =
          item.image && readSetting(SettingKey.CompletionPicturesSetting, true)
            ? await readPicture(item.image)
            : "";
        if (picture === "") {
          return item;
        }

        item.documentation = { value: `<img src="${picture}">`, supportHtml: true };
        void monaco.editor
          .getEditors()
          .find((editor) => editor.hasTextFocus())
          ?.getAction(SHOW_DETAILS_ACTION)
          ?.run();

        return item;
      },
    }),
    monaco.languages.registerInlineCompletionsProvider(SCRIPT_LANGUAGE_IDS, {
      groupId: "pmt",
      async provideInlineCompletions(model, position) {
        const list = readSetting<string[]>(SettingKey.GreyTextSetting, []).includes("pmt")
          ? await askCompletions(model, position)
          : undefined;
        const typed = list ? model.getValueInRange(list.range) : "";
        const first = list?.completions[0];
        const isAtWordEnd = !/\w/.test(
          model.getLineContent(position.lineNumber).charAt(position.column - 1),
        );

        // The likeliest word is the first Go lists, where it goes on from what is typed.
        return list && first && typed !== "" && isAtWordEnd && first.name.startsWith(typed)
          ? { items: [{ insertText: first.name, range: list.range }] }
          : { items: [] };
      },
      disposeInlineCompletions: () => undefined,
    }),
    monaco.languages.registerSignatureHelpProvider(SCRIPT_LANGUAGE_IDS, {
      signatureHelpTriggerCharacters: [" ", "="],
      async provideSignatureHelp(model, position) {
        const signature = await modelsStore.askModel(model, (text) =>
          signatureQuery({ ...text, line: position.lineNumber, column: position.column }),
        );
        if (!signature?.name) {
          return null;
        }

        const parameters = signature.parameters ?? [];

        return {
          value: {
            signatures: [
              {
                label: `${signature.name}(${parameters.join(", ")})`,
                parameters: parameters.map((label) => ({ label })),
              },
            ],
            activeSignature: 0,
            // A place past the last marks none.
            activeParameter: signature.active < 0 ? parameters.length : signature.active,
          },
          dispose: () => undefined,
        };
      },
    }),
  ];

  onScopeDispose(() => registered.forEach((made) => made.dispose()));
}

/**
 * Returns what choosing a completion writes. A key is written with its equals sign, and with its
 * braces and the caret inside them where it takes a block alone. A key with a plain value and a
 * prefix open the list again, for what comes after. A value with a space is written in quotes,
 * unless it is typed in some.
 */
function writeCompletion(
  { name, isKey, takesBlock }: Completion,
  isQuoted: boolean,
): Pick<monaco.languages.CompletionItem, "insertText" | "insertTextRules" | "command"> {
  if (isKey && takesBlock) {
    return {
      insertText: `${name.replaceAll("$", "\\$")} = {\n\t$0\n}`,
      insertTextRules: monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet,
    };
  }

  if (isKey) {
    return { insertText: `${name} = `, command: SUGGEST_AGAIN };
  }

  if (name.endsWith(":")) {
    return { insertText: name, command: SUGGEST_AGAIN };
  }

  return { insertText: name.includes(" ") && !isQuoted ? `"${name}"` : name };
}

/**
 * Returns the picture of an image file as a data address, since Monaco's markdown refuses any
 * other, and "" for a file that cannot be read.
 */
async function readPicture(path: string) {
  const response = await fetch(toFileAddress(path, PICTURE_WIDTH));
  const bitmap = response.ok
    ? await createImageBitmap(await response.blob()).catch(() => null)
    : null;
  if (bitmap === null) {
    return "";
  }

  const scale = Math.min(1, PICTURE_WIDTH / bitmap.width);
  const canvas = document.createElement("canvas");

  canvas.width = Math.round(bitmap.width * scale);
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  canvas.getContext("2d")?.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close();

  return canvas.toDataURL();
}
