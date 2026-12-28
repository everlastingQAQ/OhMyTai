// Synthetic records for the states the language check looks at: two weeks and
// more, today included, of apps in four categories.

const DAY = 86400;
/** Hours before one in the afternoon (noonZone in lab.mjs), minutes, app, category. */
const TODAY = [[4.9, 55, 'Editor', 'work'], [3.9, 25, 'Chat', 'communication'], [3.4, 45, 'Reader', 'study'], [2.5, 8, 'Chat', 'communication'], [2.3, 50, 'Editor', 'work'], [1.3, 30, 'Player', 'entertainment'], [0.7, 20, 'Notes', 'other'], [0.3, 12, 'Editor', 'work']];
const EARLIER = [[5, 90, 'Editor', 'work'], [3.3, 35, 'Chat', 'communication'], [2.6, 70, 'Reader', 'study'], [1.3, 40, 'Player', 'entertainment'], [0.5, 15, 'Notes', 'other']];

export function history(days = 40) {
  const records = [], add = (back, [hours, minutes, app, category], share = 1) =>
    // Counted from the top of the hour, not from now: how much of a record falls
    // in which hour, and so what the page says of it, is then the same every run.
    records.push({ app, category, ago: back * DAY + Math.round(hours * 3600), fromHour: true, seconds: Math.round(minutes * 60 * share) });
  for (const r of TODAY) add(0, r);
  // Unlike days, so that weeks and months have a shape; one in nine is empty.
  for (let back = 1; back <= days; back++) if (back % 9 !== 4) for (const r of EARLIER) add(back, r, 0.4 + ((back * 7) % 10) / 16);
  return records;
}

/** The apps of these records: what an English page may show that is not its own words. */
export const APPS = ['Editor', 'Chat', 'Reader', 'Player', 'Notes'];
