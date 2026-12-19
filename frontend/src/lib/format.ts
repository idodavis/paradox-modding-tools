const NUMBER_FORMAT = new Intl.NumberFormat("en");
const DATE_FORMAT = new Intl.DateTimeFormat("en", { dateStyle: "medium" });
const DAY = 24 * 60 * 60 * 1000;

/**
 * Returns a count with its noun, as "1 line" or "19,325 lines".
 * @param noun A noun whose plural adds an s.
 */
export function formatCount(count: number, noun: string) {
  return `${NUMBER_FORMAT.format(count)} ${count === 1 ? noun : `${noun}s`}`;
}

/** Returns a time of Go's as its date, as "Dec 19, 2026". */
export function formatDate(time: string) {
  return DATE_FORMAT.format(new Date(time));
}

/**
 * Returns how long ago a time of Go's was, by the days between: "today", "yesterday", "12 d ago",
 * and its date past 30 days. Go's zero time is "never".
 */
export function formatAgo(time: string, now: number) {
  const then = new Date(time);
  if (then.getFullYear() <= 1) {
    return "never";
  }

  const days = Math.floor((now - then.getTime()) / DAY);
  if (days < 1) {
    return "today";
  }
  if (days < 2) {
    return "yesterday";
  }
  return days <= 30 ? `${days} d ago` : formatDate(time);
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
