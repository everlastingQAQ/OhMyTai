// What a use is attributed to: a site when its address is known, else the app;
// and the app alone. V2 days bring both from Go (Keys into Targets). V1 days
// have neither, so `legacyOwners` applies the same rule here.

import type { TargetKind } from './contract.ts';

export interface Target { kind: TargetKind; name: string }

/** A target of one day: its "kind:name" key, and its place among equals (lower first). */
export interface Owner extends Target { key: string; rank: number }

/** What an interval belongs to with sites, and by apps only. */
export interface Own { merged: Owner; app: Owner }

/** "app:Name" or "site:domain"; rankings, filters and the pages of single apps use this key. */
export function targetKey(t: Target): string {
  return `${t.kind}:${t.name}`;
}

/** V1 owners of each interval, and the day's targets as they appear. */
export function legacyOwners(xs: { app: string; domain: string }[]): { targets: Owner[]; own: Own[] } {
  const seen = new Map<string, Owner>();
  const owner = (kind: TargetKind, name: string): Owner => {
    const key = targetKey({ kind, name }), known = seen.get(key) ?? { kind, name, key, rank: seen.size };
    seen.set(key, known);
    return known;
  };
  const own = xs.map(({ app, domain }) => ({ merged: domain ? owner('site', domain) : owner('app', app), app: owner('app', app) }));
  return { targets: [...seen.values()], own };
}
