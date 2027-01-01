/** The sentences and numbers the UI writes from facts. A name or a description from Go is shown as it is. */
import type { Cost } from "@agentclientprotocol/sdk/experimental/v2";
import { formatTimeAgo, type UseTimeAgoMessages } from "@vueuse/core";
import { groupBy, mapValues, partition, sumBy } from "es-toolkit";

import type { SentenceSegment } from "@internal/facts/models";
import type { Header } from "@internal/texture/models";
import type { Diagnostic, WinnerChange } from "@services/health/models";
import type { Difference } from "@services/publish/models";
import type { Mod, Site, State } from "@services/workspace/models";

const PLURALS = new Intl.PluralRules("en");
const ORDINALS = new Intl.PluralRules("en", { type: "ordinal" });
const SUFFIXES = { zero: "th", one: "st", two: "nd", few: "rd", many: "th", other: "th" };
const NUMBERS = new Intl.NumberFormat("en");
const LISTS = {
  conjunction: new Intl.ListFormat("en-GB"),
  disjunction: new Intl.ListFormat("en-GB", { type: "disjunction" }),
};
const ROMAN_DIGITS: [number, string][] = [
  [1000, "M"],
  [900, "CM"],
  [500, "D"],
  [400, "CD"],
  [100, "C"],
  [90, "XC"],
  [50, "L"],
  [40, "XL"],
  [10, "X"],
  [9, "IX"],
  [5, "V"],
  [4, "IV"],
  [1, "I"],
];
const DAYS = new Intl.DateTimeFormat(undefined, { day: "numeric", month: "long" });
const WEEKDAYS = new Intl.DateTimeFormat("en", { weekday: "long" });
const DAY = 86_400_000; // in milliseconds
const CLOCK = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" });

// Short units keep the install line on one line.
const AGO: UseTimeAgoMessages = {
  justNow: "just now",
  past: (text) => (/\d/.test(String(text)) ? `${text} ago` : String(text)),
  future: (text) => String(text),
  month: (count) => `${count} mo`,
  year: (count) => `${count} y`,
  day: (count) => `${count} d`,
  week: (count) => `${count} wk`,
  hour: (count) => `${count} h`,
  minute: (count) => `${count} min`,
  second: (count) => `${count} s`,
  invalid: "",
};

/** describeCount returns a count as the user reads it, such as "8" or "1,350". */
export function describeCount(count: number): string {
  return NUMBERS.format(count);
}

/**
 * describeCost returns an agent's cost as the user reads it, such as "$0.42".
 * A cost too small to show is "under $0.01". A currency that is not a
 * three-letter ISO code, such as "credits", follows the amount as given.
 */
export function describeCost(cost: Cost): string {
  if (!/^[A-Za-z]{3}$/.test(cost.currency)) return `${describeCount(cost.amount)} ${cost.currency}`;

  const format = new Intl.NumberFormat(undefined, { style: "currency", currency: cost.currency });
  const smallest =
    10 ** -(format.formatToParts(0).find((part) => part.type === "fraction")?.value.length ?? 0);
  if (cost.amount > 0 && cost.amount < smallest / 2) return `under ${format.format(smallest)}`;

  return format.format(cost.amount);
}

/** plural returns a count with its noun, such as "1 file" or "1,350 files". Without a plural form it adds an s. */
export function plural(count: number, noun: string, pluralNoun?: string): string {
  return `${describeCount(count)} ${PLURALS.select(count) === "one" ? noun : (pluralNoun ?? `${noun}s`)}`;
}

/** Returns a place as an ordinal, such as "3rd". */
export function ordinal(place: number): string {
  return `${place}${SUFFIXES[ORDINALS.select(place)]}`;
}

/** toSentence returns a text with a capital first letter, such as "Has landed titles". */
export function toSentence(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** abbreviate returns the letters an avatar shows for a name, such as GC for GitHub Copilot or Cl for Claude. */
export function abbreviate(name: string): string {
  const words = name.split(/\s+/).filter(Boolean);

  return words.length > 1 ? `${words[0]?.[0]}${words[1]?.[0]}` : name.slice(0, 2);
}

/**
 * list joins items into a phrase, such as "a, b and c", or "a, b or c" for a
 * disjunction. It is "" for no items.
 */
export function list(
  items: readonly string[],
  type: "conjunction" | "disjunction" = "conjunction",
): string {
  return LISTS[type].format(items);
}

/** toRoman returns a whole number from 1 as a Roman numeral, such as X. */
export function toRoman(number: number): string {
  let rest = number;
  let numeral = "";
  for (const [size, digit] of ROMAN_DIGITS) {
    numeral += digit.repeat(Math.floor(rest / size));
    rest %= size;
  }

  return numeral;
}

/**
 * describeError returns an error's message, or the value as text if it is not an Error. Go writes its errors starting
 * lower-case, so a first word of letters alone is capitalized; one that is a key or a path is left as it is.
 */
export function describeError(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);

  return /^[a-z]+\s/.test(message) ? toSentence(message) : message;
}

/** splitError splits an error's message into its first line and up to the given count of lines after it. */
export function splitError(error: unknown, count = Infinity): [summary: string, details: string] {
  const [summary = "", ...details] = describeError(error).split("\n");

  return [summary, details.slice(0, count).join("\n")];
}

/** matchQuery reports whether the query occurs in the texts joined by spaces, ignoring case. */
export function matchQuery(query: string, ...texts: (string | null | undefined)[]): boolean {
  const needle = query.trim().toLowerCase();

  return !needle || texts.join(" ").toLowerCase().includes(needle);
}

/** day returns a date as the user reads it, such as "21 April", or "" if the time is unset. */
export function day(date: Date | string): string {
  const parsed = parseTime(date);

  return parsed ? DAYS.format(parsed) : "";
}

/** Returns a date in short, such as "12 Nov", or "12 Nov 2025" in another year. It is "" if unset. */
export function shortDay(date: Date | string): string {
  const parsed = parseTime(date);
  if (!parsed) return "";
  const isThisYear = parsed.getFullYear() === new Date().getFullYear();

  return parsed.toLocaleDateString(undefined, {
    day: "numeric",
    month: "short",
    year: isThisYear ? undefined : "numeric",
  });
}

/** parseTime returns a time as a Date, or undefined if it is unset. */
export function parseTime(time: Date | string): Date | undefined {
  const parsed = new Date(time);

  // Go writes an unset time as the year 1.
  return parsed.getFullYear() > 1 ? parsed : undefined;
}

/** describeAge returns how long ago a time was, short as "4 min ago" or long as "4 minutes ago". */
export function describeAge(time: Date | string, wording: "short" | "long"): string {
  const parsed = parseTime(time);

  return parsed ? formatTimeAgo(parsed, wording === "short" ? { messages: AGO } : {}) : "";
}

/**
 * describeDuration returns a length of time in milliseconds as "48s",
 * "1m 12s" or "1h 5m".
 */
export function describeDuration(milliseconds: number): string {
  const seconds = Math.max(0, Math.floor(milliseconds / 1000));
  const minutes = Math.floor(seconds / 60);
  if (minutes >= 60) return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;

  return minutes ? `${minutes}m ${seconds % 60}s` : `${seconds}s`;
}

/** bytes returns a size as the user reads it, such as "1.2 MB". */
export function bytes(count: number): string {
  const megabytes = count >= 1048576;

  return new Intl.NumberFormat(undefined, {
    style: "unit",
    unit: megabytes ? "megabyte" : "kilobyte",
    maximumFractionDigits: 1,
  }).format(count / (megabytes ? 1048576 : 1024));
}

/** describePicture returns a picture's size from its header, such as "512 by 512, 184 KB". */
export function describePicture(header: Header): string {
  return `${header.width} by ${header.height}, ${bytes(header.bytes)}`;
}

export function joinSegments(segments: readonly SentenceSegment[] | null | undefined): string {
  return (segments ?? []).map((segment) => segment.text).join("");
}

/** splitSubject returns what a diagnostic is about as one segment. */
export function splitSubject(diagnostic: Diagnostic): SentenceSegment[] {
  return [{ text: diagnostic.key, style: diagnostic.isFile ? "path" : "" }];
}

/** findOwner returns the id of the mod a diagnostic is about: the first mod it names, else its origin. */
export function findOwner(diagnostic: Diagnostic): string {
  return diagnostic.mods?.[0] ?? diagnostic.origin;
}

/** toSiteKey returns the key of a diagnostic's first site, such as "path:line", or "" if it has none. */
export function toSiteKey(diagnostic: Diagnostic): string {
  return describeSiteKey(diagnostic.sites?.[0]);
}

/** listSiteKeys returns the keys of a diagnostic's first site and its repeats' sites. */
export function listSiteKeys(diagnostic: Diagnostic): string[] {
  return [diagnostic.sites?.[0], ...(diagnostic.repeats ?? [])]
    .map(describeSiteKey)
    .filter(Boolean);
}

/** describeSiteKey returns the key of a site, such as "path:line", or "" for none. */
function describeSiteKey(site: Site | undefined): string {
  return site ? `${site.place.path}:${site.line}` : "";
}

/** countDiagnostics returns how many diagnostics a set of rows stands for, repeats included. */
export function countDiagnostics(diagnostics: readonly Diagnostic[]): number {
  return sumBy(diagnostics, (diagnostic) => diagnostic.count);
}

/** countDiagnosticsBy returns the diagnostics count for each key the key function gives. */
export function countDiagnosticsBy(
  diagnostics: readonly Diagnostic[],
  key: (diagnostic: Diagnostic) => string,
): Record<string, number> {
  return mapValues(groupBy(diagnostics, key), countDiagnostics);
}

/** Returns the two labels every page gives a mod: whose it is, and where its folder comes from. */
export function labelMod({ external, workshop }: Mod): { type: string; source: string } {
  return { type: external ? "External" : "Yours", source: workshop ? "Workshop" : "Local" };
}

/** Returns how many keys and files change winner, such as "3 definitions and 1 file". */
export function countWinners(changes: readonly WinnerChange[]): string {
  const [files, definitions] = partition(changes, ({ isFile }) => isFile);

  return list([
    ...(definitions.length ? [plural(definitions.length, "definition")] : []),
    ...(files.length ? [plural(files.length, "file")] : []),
  ]);
}

/**
 * Returns a time such as "today at 14:02", "Monday at 20:05" within a week or "21 April at 20:05",
 * or "" if it is unset. A comma in place of "at" is for a time that stands alone.
 */
export function describeTime(time: Date | string, separator: " at " | ", " = " at "): string {
  const parsed = parseTime(time);
  if (!parsed) return "";
  const isToday = parsed.toDateString() === new Date().toDateString();
  // Seven days away, the weekday's name is today's again.
  const isThisWeek = Math.abs(Date.now() - parsed.getTime()) < 6 * DAY;
  const day = isToday ? "today" : (isThisWeek ? WEEKDAYS : DAYS).format(parsed);

  return `${day}${separator}${CLOCK.format(parsed)}`;
}

/** Returns when an install was scanned, such as "scanned 4 min ago" or "not scanned". */
export function describeScan(scannedAt: string): string {
  const age = describeAge(scannedAt, "short");

  return age ? `scanned ${age}` : "not scanned";
}

/** describeLexicon returns what a workspace's schema declares, such as "612 effects, 981 triggers, 44 scope types". */
export function describeLexicon(state: State): string {
  const counts = [
    plural(state.effects, "effect"),
    plural(state.triggers, "trigger"),
    plural(state.scopes, "scope type"),
  ];

  return counts.join(", ");
}

/** MARKS holds, for each status of a difference, its letter, color, and words in a count ("3 new") and a sentence. */
export const MARKS: Readonly<
  Record<string, { letter: string; color: string; count: string; sentence: string }>
> = {
  changed: { letter: "M", color: "text-warning", count: "changed", sentence: "changed" },
  added: { letter: "A", color: "text-success", count: "new", sentence: "is new" },
  removed: { letter: "D", color: "text-error", count: "removed", sentence: "was removed" },
};

/** DIFFERENCE_FIELDS holds the label of each listing field a difference can name. */
const DIFFERENCE_FIELDS: Readonly<Record<string, string>> = {
  title: "Title",
  description: "Description",
  tags: "Tags",
  previews: "Gallery",
  dlc: "Required DLC",
  dependencies: "Dependencies",
  version: "Version",
};

export function toDifferenceId({ field, relativePath = "" }: Difference): string {
  return `${field}:${relativePath}`;
}

/** describeDifferenceLabel returns the label of what a difference changes. */
export function describeDifferenceLabel({ field, relativePath = "" }: Difference): string {
  return relativePath || (DIFFERENCE_FIELDS[field] ?? field);
}

/** describeDifference summarizes a difference in a few characters. */
export function describeDifference({
  field,
  added,
  removed,
  gained,
  lost,
  before,
  after,
}: Difference): string {
  const items = [
    ...(added ?? []).map((item) => `+${item}`),
    ...(removed ?? []).map((item) => `−${item}`),
  ];
  const lines = [gained ? `+${gained}` : "", lost ? `−${lost}` : ""].filter(Boolean);
  // A mod put in a collection has a place only after the upload.
  const start = field === "mods" && !before ? "" : `${before ?? ""} → `;
  const values = before || after ? `${start}${after ?? ""}` : "";

  return (items.length ? items : lines).join(" ") || values;
}
