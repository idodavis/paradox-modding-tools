import type { SentencePart } from "@internal/document";
import type { Install } from "@services/app";

const NUMBER_FORMAT = new Intl.NumberFormat("en");
const DATE_FORMAT = new Intl.DateTimeFormat("en", { dateStyle: "medium" });
const LIST_FORMAT = new Intl.ListFormat("en", { type: "conjunction" });
const MINUTE = 60 * 1000;
const DAY = 24 * 60 * MINUTE;

/** Returns a number with its thousands apart, as "19,325". */
export function formatNumber(count: number) {
  return NUMBER_FORMAT.format(count);
}

/** Returns the parts of a sentence as one list, as "its name, its version, and its folder". */
export function formatList(listed: string[]) {
  return LIST_FORMAT.format(listed);
}

/**
 * Returns a count with its noun, as "1 line" or "19,325 lines".
 * @param noun A noun whose plural adds an s.
 */
export function formatCount(count: number, noun: string) {
  return `${formatNumber(count)} ${count === 1 ? noun : `${noun}s`}`;
}

/** Returns what a finding says as one text, its facts drawn no other way than its words. */
export function joinSentence(sentence: SentencePart[] | null) {
  return (sentence ?? []).map((sentencePart) => sentencePart.text).join("");
}

/** Returns a time of Go's as its date, as "Dec 19, 2026". */
export function formatDate(time: string) {
  return DATE_FORMAT.format(new Date(time));
}

/**
 * Returns how long ago a time of Go's was: "just now" under a minute, then by the days between,
 * "today", "yesterday", "12 d ago", and its date past 30 days. Go's zero time, or none, is "never".
 */
export function formatAgo(time: string | undefined, now: number) {
  const then = new Date(time ?? 0);
  if (time === undefined || then.getFullYear() <= 1) {
    return "never";
  }

  const age = now - then.getTime();
  if (age < MINUTE) {
    return "just now";
  }

  const days = Math.floor(age / DAY);
  if (days < 1) {
    return "today";
  }
  if (days < 2) {
    return "yesterday";
  }
  return days <= 30 ? `${days} d ago` : formatDate(time);
}

/** Returns an install's version and when PMT last scanned it, as "1.21.2, scanned today". */
export function formatScan(install: Pick<Install, "version" | "scannedAt">, now: number) {
  return `${install.version}, scanned ${formatAgo(install.scannedAt, now)}`;
}

/** Returns how long something has run, as "45 s" or "3 min". */
export function formatDuration(milliseconds: number) {
  const seconds = Math.floor(milliseconds / 1000);

  return seconds < 60 ? `${seconds} s` : `${Math.floor(seconds / 60)} min`;
}

/**
 * Returns what went wrong as text: an error's first line and up to three more. Go writes an error
 * in lower case, so a first word of letters alone gets its capital, and a key or a path is left.
 */
export function formatError(error: unknown) {
  const text = (error instanceof Error ? error.message : String(error)).trim();
  const sentence = /^[a-z]+\s/.test(text) ? text.charAt(0).toUpperCase() + text.slice(1) : text;

  return sentence.split("\n", 4).join("\n");
}
