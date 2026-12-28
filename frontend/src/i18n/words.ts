// Texts in both languages. Every area of the page keeps its own catalogue, so
// that none depends on a file that all the others write into:
//
//   const t = words({
//     pause: both('暂停', 'Pause'),
//     apps: both((n: number) => `${n} 个应用`, (n: number) => plural(n, 'app', 'apps')),
//   });
//
// `t.pause` is in the language in force at the time it is read. Read it where
// it is shown: what is put aside in a constant keeps the language it had. A
// text that lacks a language does not type-check.

import { language } from './lang.ts';

export type Both<T> = readonly [zh: T, en: T];

/** A text, or one that is put together from values; the English one takes what the Chinese one does. */
export function both(zh: string, en: string): Both<string>;
export function both<A extends unknown[]>(zh: (...a: A) => string, en: (...a: NoInfer<A>) => string): Both<(...a: A) => string>;
export function both<T>(zh: T, en: T): Both<T> {
  return [zh, en];
}

export type Words<C> = { readonly [K in keyof C]: C[K] extends Both<infer T> ? T : never };

export function words<C extends Record<string, Both<unknown>>>(catalogue: C): Words<C> {
  const out = {};
  for (const [key, [zh, en]] of Object.entries(catalogue)) {
    Object.defineProperty(out, key, { enumerable: true, get: () => (language() === 'en' ? en : zh) });
  }
  return out as Words<C>;
}
