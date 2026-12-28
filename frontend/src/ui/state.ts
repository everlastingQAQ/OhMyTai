// What the pages are drawn from. Views read it; only app.ts changes it.

import type { Kinds } from '../data/categories.ts';
import type { DayModel } from '../data/model.ts';
import type { By } from '../data/stats.ts';
import type { DaySum } from '../data/sums.ts';
import type { Within } from '../data/within.ts';
import type { DayEdits } from './line-edit.ts';

export interface UiState {
  /** 概览, or the page of one app. */
  page: 'time' | 'app';
  by: By;
  /** A day of the span shown; null is today, whatever day that becomes. */
  date: string | null;
  /** The first and last day of a range, while `by` is 'range'. */
  range: [from: string, to: string] | null;
  /** That range is the part a column of another one stands for, not one that was picked. */
  part: boolean;
  /** The part of a day picked out: one hour, or a stretch zoomed into. */
  within: Within | null;
  /** The category picked out of everything. */
  cat: string | null;
  /** Ranking key ("app:Name" / "site:domain") of the app the page is about. Kept in memory only. */
  app: string | null;
  /** Where that page was opened from, for the bar on top. */
  under: 'time' | 'apps';
  /** The whole ranking is shown. */
  all: boolean;
  /** How often more of the list beside it was asked for. */
  more: number;
}

/** Under this key `opened` holds the row of the apps under a minute; no app has it. */
export const GATHERED = 'brief';

export const START: UiState = { page: 'time', by: 'day', date: null, range: null, part: false, within: null, cat: null, app: null, under: 'time', all: false, more: 0 };

/** What a desktop host knows about the apps, by the name the day shows. */
export interface AppBook {
  /** The rules are away: they are being read or saved, and nothing can be changed. */
  readonly busy: boolean;
  /** Nothing is known yet of the categories, but soon will be. */
  readonly early: boolean;
  /** Every category there is. */
  readonly kinds: Kinds;
  /** The one an app is in, by all that is known; null for an app nobody knows here. */
  category(name: string): string | null;
  icon(name: string): string | null;
  /**
   * How it is treated from now on: turned off by itself, and whether it is
   * counted at all (another rule may stop it). Null when it cannot be changed here.
   */
  rule(name: string): { off: boolean; counts: boolean } | null;
  /** What the list of apps says of one: its category and the other names merged into it; only where there is such a list. */
  entry?(name: string): { id: string; key: string | null; category: string; parts: { name: string }[] } | null;
  /** Of a merged app, the names that are not recorded while others are, and the word for recording them. */
  gaps?(name: string): { off: string[]; resume: string | null } | null;
  /** The page of an app is shown. */
  shows?(name: string): void;
  /** Names on the page that still have no icon. */
  want(names: string[]): void;
  /** Called with a name and its icon, or with nothing when rules changed. */
  listen(cb: (name?: string, src?: string) => void): () => void;
}

/** What a desktop host has of the sites' own icons, by domain. */
export interface SiteIcons {
  icon(site: string): string | null;
  /** Sites on the page that show their letter. */
  want(sites: string[]): void;
  /** Called with a site and its icon, or with null when it has none any more. */
  listen(cb: (site: string, src: string | null) => void): () => void;
}

export interface ViewCtx {
  state: UiState;
  today: string;
  /** Before it nothing was recorded. */
  firstDate: string | null;
  /** A data source is connected. */
  connected: boolean;
  kinds: Kinds;
  /** The whole of a day, under the categories its apps are in now: undefined until it has been read, null when that failed. */
  day(date: string): DayModel | null | undefined;
  /** What a day adds up to, likewise, once that has been read. */
  sum(date: string): DaySum | undefined;
  sumsFailed: boolean;
  book: AppBook | null;
  /** Where recorded time can be corrected. */
  edits?: DayEdits | null;
  sites: SiteIcons | null;
  /** The browsers whose sites are shown, by ranking key, true where all of them are; and `GATHERED`. */
  opened: ReadonlyMap<string, boolean>;
}
