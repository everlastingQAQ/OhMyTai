// In the list of what the time went to, the apps used for less than a minute
// are gathered into one row after all the others.

/** Used for less than this in what is shown, in seconds, is brief. */
export const BRIEF = 60;

/**
 * `rows`, the longest first, parted into those listed one by one and those
 * gathered. None are where that would make a row of a single one, or where no
 * other row would be left beside theirs.
 */
export function gathered<T extends { seconds: number }>(rows: readonly T[]): { listed: T[]; brief: T[] } {
  const brief = rows.filter((r) => r.seconds < BRIEF);
  return brief.length < 2 || brief.length === rows.length ? { listed: [...rows], brief: [] } : { listed: rows.filter((r) => r.seconds >= BRIEF), brief };
}
