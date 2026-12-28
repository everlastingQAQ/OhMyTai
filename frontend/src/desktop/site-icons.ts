// The icons of sites, as this computer keeps them: asked of the background for
// the sites on the pages, and again when it says that something about websites
// has changed. What was had stays up until the answer says otherwise.

import { judge } from '../ui/ground.ts';
import type { SiteIcons } from '../ui/state.ts';
import type { Desktop } from './host.ts';

/** How many sites one request may name. */
const MOST = 64;
const PNG = /^iVBORw0KGgo[A-Za-z0-9+/]+=*$/;
/** A redrawn icon is at most 20 KiB. */
const MAX_B64 = 28 * 1024;

export function createSiteIcons(d: Desktop, look = judge): SiteIcons & { stop(): void } {
  const had = new Map<string, string>();
  /** Every site ever wanted, and those of them still to be asked about. */
  const known = new Set<string>(), queue = new Set<string>();
  const listeners = new Set<(site: string, src: string | null) => void>();
  let rev = d.status?.websitesRev, working = false, stopped = false;

  async function flush(): Promise<void> {
    if (working) return;
    working = true;
    try {
      while (!stopped && d.ready && queue.size) {
        const sites = [...queue].slice(0, MOST), asked = rev;
        for (const site of sites) queue.delete(site);
        let icons: unknown;
        try {
          icons = (await d.call('websites.icons', { sites }) as { icons?: unknown } | null)?.icons;
        } catch {
          // Asked again when they are next wanted.
          for (const site of sites) known.delete(site);
          return;
        }
        if (!icons || typeof icons !== 'object') continue;
        const got = sites.map((site) => {
          const png = Object.hasOwn(icons, site) ? (icons as Record<string, unknown>)[site] : null;
          return [site, typeof png === 'string' && png.length <= MAX_B64 && PNG.test(png) ? `data:image/png;base64,${png}` : null] as const;
        });
        // Each is shown only once it is known which ground it lies on.
        await Promise.all(got.map(([, src]) => src && look(src)));
        // Something changed meanwhile: these are in the queue again.
        if (stopped || rev !== asked) continue;
        for (const [site, src] of got) {
          if (src === (had.get(site) ?? null)) continue;
          if (src) had.set(site, src); else had.delete(site);
          for (const l of [...listeners]) l(site, src);
        }
      }
    } finally { working = false; }
  }

  const off = d.onStatus((s) => {
    if (s.websitesRev === rev) return;
    rev = s.websitesRev;
    for (const site of known) queue.add(site);
    void flush();
  });

  return {
    icon: (site) => had.get(site) ?? null,
    want(sites) {
      for (const site of sites) {
        if (known.has(site)) continue;
        known.add(site);
        queue.add(site);
      }
      void flush();
    },
    listen(cb) {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    stop() { stopped = true; off(); listeners.clear(); queue.clear(); },
  };
}
