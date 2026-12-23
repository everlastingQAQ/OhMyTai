// What the pages are drawn from. Views read it; only app.ts changes it.

import type { Kinds } from '../data/categories.ts';
import type { DayModel } from '../data/model.ts';
import type { By } from '../data/stats.ts';
import type { DaySum } from '../data/sums.ts';

export interface UiState {
  /** 概览, or the page of one app. */
  page: 'time' | 'app';
  by: By;
  /** A day of the span shown; null is today, whatever day that becomes. */
  date: string | null;
  /** The hour picked out of a day. */
  hour: number | null;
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

export const START: UiState = { page: 'time', by: 'day', date: null, hour: null, cat: null, app: null, under: 'time', all: false, more: 0 };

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
  /** Names on the page that still have no icon. */
  want(names: string[]): void;
  /** Called with a name and its icon, or with nothing when rules changed. */
  listen(cb: (name?: string, src?: string) => void): () => void;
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
  animate: boolean;
  book: AppBook | null;
}
