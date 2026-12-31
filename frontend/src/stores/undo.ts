import { Events } from "@wailsio/runtime";
import { defineStore } from "pinia";
import { shallowRef } from "vue";

import { confirm, reportError, toast } from "@/lib/feedback";
import { nameOf } from "@/lib/file";
import { describeError, list, plural } from "@/lib/format";
import {
  applyEdits,
  findByPath,
  flushTexts,
  isAtVersion,
  sendText,
  takeTurn,
  writeUnchanged,
  type Model,
} from "@/pages/code/editor/models";
import type { FileEdit } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

import { useEditorStore } from "./editor";
import { useWorkspaceStore } from "./workspace";

/** The two ways over a step. A Monaco model has a method of each name. */
export type Direction = "undo" | "redo";

const OPPOSITE = { undo: "redo", redo: "undo" } as const;

/** One file's part of a step, with the edit that each direction makes of it. */
interface StepPart {
  redo: FileEdit;
  /** Missing until the step is first done. */
  undo?: FileEdit;
  /** The alternative version of the file's model that each direction starts from, if it was open. */
  versions: Partial<Record<Direction, number>>;
}

/** The hash of each file at and under a path, by its path below it. */
type FileState = Partial<Record<string, string>>;

/** A file or folder that a step moves. It makes one with no `from`, and deletes one with no `to`. */
export interface Move {
  from: string;
  to: string;
  /** Where it is in PMT's trash while it is deleted. */
  trashed?: string;
  /** Its files as the step put it there. */
  state?: FileState;
}

/** One change over any number of files, taken back and done again as a whole. */
export interface Step {
  label: string;
  parts: StepPart[];
  moves: Move[];
}

const MAX_STEPS = 50;
const MAX_NAMED = 8;

/** The one undo for what changes several files, or files that are not open. */
export const useUndoStore = defineStore("undo", () => {
  /** The steps that each direction can take, the next one last. */
  const steps = shallowRef<Record<Direction, Step[]>>({ undo: [], redo: [] });
  const queue = { turn: Promise.resolve() as Promise<unknown> };
  /** The workspace that the steps are of. One that opens again keeps them. */
  let workspaceId = "";
  Events.On("workspace:opened", ({ data: id }) => {
    if (id !== workspaceId) steps.value = { undo: [], redo: [] };
  });

  function record(step: Step): void {
    workspaceId = useWorkspaceStore().activeId();
    steps.value = { undo: [...steps.value.undo, step].slice(-MAX_STEPS), redo: [] };
  }

  /**
   * Does the edits that Go answers with, once it has the newest text of every file, and the moves
   * as one step. Returns null where nothing of it could be done.
   */
  function edit(
    label: string,
    ask: () => Promise<FileEdit[] | null>,
    moves: Move[] = [],
  ): Promise<Step | null> {
    return takeTurn(queue, async () => {
      await flushTexts();
      const parts = ((await ask()) ?? []).map((redo) => ({ redo, versions: {} }));
      const step = { label, parts, moves };
      if (!(await take(step, "redo"))) return null;
      record(step);

      return step;
    });
  }

  function move(label: string, moves: Move[]): Promise<Step | null> {
    return edit(label, () => Promise.resolve([]), moves);
  }

  async function makeFolder(path: string): Promise<Step> {
    await workspace.CreateFolder(path);

    return recordMade("New folder", [path]);
  }

  async function recordMade(label: string, paths: string[]): Promise<Step> {
    const moves = paths.map(async (to) => ({ from: "", to, state: await readState(to) }));
    const step = { label, parts: [], moves: await Promise.all(moves) };
    record(step);

    return step;
  }

  /** Takes a step back, wherever it stands among the others. One that cannot go stays there. */
  function undo(step: Step): Promise<void> {
    return takeTurn(queue, async () => {
      if (steps.value.redo.includes(step)) return;
      if (await take(step, "undo")) pass(step, "undo");
    });
  }

  /**
   * Takes the newest step back or does it again. In a model it is the step whose change the model's
   * own undo or redo would make next, and that undo or redo alone where there is none.
   */
  function go(direction: Direction, model?: Model | null): Promise<void> {
    return takeTurn(queue, async () => {
      const step = model ? await findStep(model, direction) : steps.value[direction].at(-1);
      if (!step) {
        void model?.model[direction]();

        return;
      }

      if (!(await take(step, direction))) {
        // What is in a move's way may be gone later, so its step waits behind the others. A text
        // typed in since never goes back.
        const others = steps.value[direction].filter((other) => other !== step);
        const waiting = step.moves.length ? [step, ...others] : others;
        steps.value = { ...steps.value, [direction]: waiting };

        return;
      }

      pass(step, direction);
      // A change in the user's own editor alone is seen there.
      if (model && step.parts.length === 1 && !step.moves.length) return;
      const title = direction === "undo" ? "Undone" : "Done again";
      toast?.add({ title, description: step.label });
    });
  }

  async function findStep(model: Model, direction: Direction): Promise<Step | undefined> {
    for (const step of steps.value[direction].toReversed()) {
      const part = step.parts.find(({ redo }) => findByPath(redo.path) === model);
      if (part && (await isAtStep(model, part, direction))) return step;
    }

    return undefined;
  }

  function pass(step: Step, direction: Direction): void {
    const opposite = OPPOSITE[direction];
    steps.value = {
      ...steps.value,
      [direction]: steps.value[direction].filter((other) => other !== step),
      [opposite]: [...steps.value[opposite], step],
    };
  }

  /**
   * Takes a step in a direction. What cannot go, as a file typed in since, leaves the step and is
   * named. Returns false, with the step as it was, where nothing went or the user declined.
   */
  async function take(step: Step, direction: Direction): Promise<boolean> {
    await flushTexts();
    if (!(await agree(step, direction))) return false;
    const left: string[] = [];
    const parts: StepPart[] = [];
    const moves: Move[] = [];
    const closed: StepPart[] = [];
    await Promise.all(
      step.parts.map(async (part) => {
        const model = findByPath(part.redo.path);
        if (!model) closed.push(part);
        else if (await takePart(model, part, direction)) parts.push(part);
        else left.push(`${model.place.relativePath} has changed since`);
      }),
    );

    if (closed.length) {
      const edits = closed.flatMap((part) => part[direction] ?? []);
      const applied = await workspace.ApplyEdits(edits);
      left.push(...(applied.left ?? []));
      for (const back of applied.undo ?? []) {
        const part = closed.find(({ redo }) => redo.path === back.path);
        if (!part) continue;
        if (part[direction]?.hash) {
          part[OPPOSITE[direction]] = back;
          parts.push(part);
        } else moves.push({ from: "", to: back.path, state: await readState(back.path) });
      }
    }

    // What was moved last goes back first.
    for (const entry of direction === "undo" ? step.moves.toReversed() : step.moves) {
      try {
        await takeMove(entry, direction);
        moves.push(entry);
      } catch (error) {
        left.push(describeError(error));
      }
    }

    if (left.length) nameLeft(left);
    if (!parts.length && !moves.length) return false;
    step.parts = parts;
    step.moves = direction === "undo" ? moves.reverse() : moves;

    return true;
  }

  return { steps, edit, move, makeFolder, recordMade, undo, go };
});

export function offerUndo(step: Step, title: string, description = ""): void {
  const onClick = () => void useUndoStore().undo(step);
  toast?.add({ title, description, color: "success", actions: [{ label: "Undo", onClick }] });
}

/**
 * Takes an open file over its part of a step, and saves it if it had nothing unsaved. Returns
 * false, with nothing changed, where its text is not the one the edit is for.
 */
function takePart(model: Model, part: StepPart, direction: Direction): Promise<boolean> {
  return takeTurn(model, async () => {
    const { model: text } = model;
    const edit = part[direction];
    // What was typed on a text that the disk no longer has is left to the user.
    if (!edit || (!part.undo && model.diskFile)) return false;
    await sendText(model);
    if (model.textHash !== edit.hash || !isAtVersion(model, model.sentVersion)) return false;
    const { unsaved } = model;
    if (isOwnNext(text, part, direction)) void text[direction]();
    else {
      const start = text.getAlternativeVersionId();
      const edits = edit.edits ?? [];
      // An undo of its own in a file that has none would bring the change back in that file alone.
      const isSilent = direction === "undo" && isUntouched(text);
      const inverse = isSilent ? text.applyEdits(edits, true) : applyEdits(model, edits);
      const opposite = OPPOSITE[direction];
      part.versions = { [direction]: start, [opposite]: text.getAlternativeVersionId() };
      await sendText(model);
      part[opposite] = { path: edit.path, hash: model.textHash, edits: inverse };
    }

    if (!unsaved) {
      await writeUnchanged(model).catch((error: unknown) => reportError(error, "step"));
    }

    return true;
  });
}

async function isAtStep(model: Model, part: StepPart, direction: Direction): Promise<boolean> {
  if (!isUntouched(model.model) && !isOwnNext(model.model, part, direction)) return false;
  await takeTurn(model, () => sendText(model));

  // The versions alone do not tell, since a file opened again may count them anew.
  return model.textHash === part[direction]?.hash;
}

function isUntouched(text: Model["model"]): boolean {
  return !text.canUndo() && !text.canRedo();
}

/**
 * Tells whether a text's own undo or redo leads from one of a part's versions to the other. It is
 * tried and put back, since Monaco does not say what a redo holds.
 */
function isOwnNext(text: Model["model"], { versions }: StepPart, direction: Direction): boolean {
  const start = text.getAlternativeVersionId();
  if (start !== versions[direction]) return false;
  void text[direction]();
  const end = text.getAlternativeVersionId();
  if (end !== start) void text[OPPOSITE[direction]]();

  return end === versions[OPPOSITE[direction]];
}

async function takeMove(move: Move, direction: Direction): Promise<void> {
  const [from, to] = direction === "undo" ? [move.to, move.from] : [move.from, move.to];
  if (from && to) return useEditorStore().rename(from, to);
  if (to) {
    await workspace.Restore(move.trashed ?? "", to);
    move.state = await readState(to);
  } else move.trashed = await workspace.Delete(from);
}

async function readState(path: string): Promise<FileState> {
  return (await workspace.ReadState(path)) ?? {};
}

/** Names the files that a move would delete and that are new or changed since the step put them there. */
async function listChanged(move: Move, direction: Direction): Promise<string[]> {
  const [path, target] = direction === "undo" ? [move.to, move.from] : [move.from, move.to];
  const { state } = move;
  if (target || !state) return [];
  // What is gone already has nothing to lose, and the move itself says that it is.
  const current = await readState(path).catch((): FileState => ({}));

  return Object.entries(current).flatMap(([rel, hash]) =>
    state[rel] === hash ? [] : [rel === "." ? nameOf(path) : `${nameOf(path)}/${rel}`],
  );
}

/** Asks before a step takes files to PMT's trash that have changed since. Returns whether it may go on. */
async function agree(step: Step, direction: Direction): Promise<boolean> {
  const changed = (
    await Promise.all(step.moves.map((move) => listChanged(move, direction)))
  ).flat();
  if (!changed.length) return true;
  const isOne = changed.length === 1;
  const choice = await confirm.open({
    title: direction === "undo" ? "Undo and delete?" : "Delete again?",
    body: `${list(nameSome(changed))} ${isOne ? "has" : "have"} changed since "${step.label}", and ${isOne ? "goes" : "go"} to PMT's trash with it.`,
    confirm: "Delete",
    destructive: true,
  });

  return choice === true;
}

function nameSome(names: string[]): string[] {
  const rest = names.length - MAX_NAMED;

  return rest > 0 ? [...names.slice(0, MAX_NAMED), `${rest} more`] : names;
}

/** Says of files that an act has not changed why each was left. */
export function nameLeft(left: string[]): void {
  toast?.add({
    title: `${plural(left.length, "file")} left as ${left.length === 1 ? "it is" : "they are"}`,
    description: nameSome(left).join("\n"),
    color: "warning",
    ui: { description: "whitespace-pre-wrap" },
  });
}
