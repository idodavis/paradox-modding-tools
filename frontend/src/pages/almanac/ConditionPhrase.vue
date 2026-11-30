<!-- A condition in words, each word colored by what it is to the engine, each definition it names a chip. -->
<script lang="ts">
import { KeywordClass } from "@internal/lang/models";
import type { Condition, Node } from "@services/almanac/models";
import DefinitionPill from "./DefinitionPill.vue";
import { labelOf } from "./NodePicture.vue";

/**
 * A Tone is what a word is to the engine, which picks its color: a logical or conditional keyword, a list block, a
 * scope, a check that is required to hold or refused, any other value, or an aside.
 */
type Tone = "logic" | "list" | "scope" | "required" | "refused" | "value" | "aside";
/** A Piece is words of one tone, or a definition as a chip with a comma after it where a list goes on. */
type Piece = { text: string; tone: Tone } | { node: Node; comma: boolean };

function word(text: string, tone: Tone): Piece {
  return { text, tone };
}

/** joinNodes returns definitions as chips, "A, B or C". */
function joinNodes(nodes: Node[]): Piece[] {
  return nodes.flatMap((node, position) => [
    ...(position && position === nodes.length - 1 ? [word("or", "logic")] : []),
    { node, comma: position < nodes.length - 2 },
  ]);
}

/** isGranter reports whether a condition is what grants a parameter: definitions with no words of their own. */
export function isGranter(condition: Condition): boolean {
  return !condition.text && !!condition.nodes?.length;
}

/**
 * describeHaving returns the word for having what grants a parameter: "with", or where it is refused, "without" the
 * one or "with none of" the several.
 */
export function describeHaving(condition: Condition, refused: boolean): string {
  return !refused ? "with" : (condition.nodes?.length ?? 0) > 1 ? "with none of" : "without";
}

/**
 * phrase returns one condition as a modder reads it in a box, its check green where it is required to hold and red
 * where it is refused: "not has trait Brave", "faith is root.faith". A condition with no words of its own, as a
 * parameter, is what grants it, "Vegetarians (tradition)": the word before it says whether it must be had. A block
 * that negates what is under it, as "none of", is red.
 */
export function phrase(condition: Condition, refused: boolean): Piece[] {
  const nodes = condition.nodes ?? [];
  const check: Tone = refused ? "refused" : "required";
  if (isGranter(condition)) {
    const kinds = [...new Set(nodes.map((node) => node.what))].join(", ");
    return [...joinNodes(nodes), word(`(${kinds})`, "aside")];
  }
  const block = condition.class === KeywordClass.KeywordClassList ? "list" : condition.negated ? "refused" : "logic";
  const value = !nodes.length && (condition.title || condition.value);
  return [
    ...(condition.negated && !condition.class ? [word("not", "refused")] : []),
    ...(condition.subject ? [word(condition.subject, "scope")] : []),
    ...(condition.text ? [word(condition.text, condition.class ? block : check)] : []),
    ...joinNodes(nodes),
    ...(value ? [word(value, condition.scope ? "scope" : "value")] : []),
  ];
}

/**
 * describeGate returns the word of the pill of what a bonus holds under, from its first condition: "only with",
 * "only without" or "only with none of" for what grants a parameter, else "only if" or "only if not".
 */
export function describeGate(conditions: Condition[]): string {
  const [first] = conditions;
  if (first && isGranter(first)) return `only ${describeHaving(first, !!first.negated)}`;
  return first?.negated ? "only if not" : "only if";
}

/**
 * describeConditions returns conditions in plain words for a tooltip, a line each, a block's own indented under it.
 * With no dot to say it, having what grants a parameter takes a word: "has", or, negated, "lacks" the one or "has
 * none of" the several.
 */
export function describeConditions(conditions: Condition[] | null | undefined, depth = 0): string[] {
  return (conditions ?? []).flatMap((condition) => {
    const count = condition.text ? 0 : (condition.nodes?.length ?? 0);
    const verb = !count ? [] : [!condition.negated ? "has" : count > 1 ? "has none of" : "lacks"];
    const words = phrase(condition, false).map((piece) =>
      "text" in piece ? piece.text : labelOf(piece.node) + (piece.comma ? "," : ""),
    );
    return ["  ".repeat(depth) + [...verb, ...words].join(" "), ...describeConditions(condition.conditions, depth + 1)];
  });
}
</script>

<script setup lang="ts">
defineProps<{ pieces: Piece[] }>();

const TONES: Record<Tone, string> = {
  logic: "text-(--syn-keyword)",
  list: "text-(--orange)",
  scope: "text-(--syn-link)",
  required: "text-(--green)",
  refused: "text-(--red)",
  value: "text-highlighted",
  aside: "text-dimmed",
};
</script>

<template>
  <span class="flex flex-wrap items-center gap-x-1.5 gap-y-1">
    <template v-for="(piece, position) in pieces" :key="position">
      <span v-if="'text' in piece" :class="TONES[piece.tone]">{{ piece.text }}</span>
      <span v-else class="inline-flex max-w-full items-center"
        ><DefinitionPill :shown="piece.node" class="text-(--syn-reference)" /><template v-if="piece.comma"
          >,</template
        ></span
      >
    </template>
  </span>
</template>
