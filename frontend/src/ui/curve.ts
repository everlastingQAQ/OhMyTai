// The shape of a curve through the hours of a day, apart from how it is drawn.
// It never tells of use where there was none: over an hour without any it lies
// on the ground for the whole of that hour, and between two points it never
// leaves what lies between their values.

/** Hours from midnight and the value there. */
export type Point = readonly [hour: number, value: number];

/**
 * One stretch of curve for each run of hours with use, through each hour's
 * value at its middle. It comes from the ground where the hour before has no
 * use and goes back to it likewise; at midnight it starts and ends level.
 */
export function runs(values: readonly number[]): Point[][] {
  const out: Point[][] = [], n = values.length;
  for (let h = 0; h < n; h++) {
    if (!(values[h]! > 0)) continue;
    const run: Point[] = [[h, h ? 0 : values[h]!]];
    for (; h < n && values[h]! > 0; h++) run.push([h + 0.5, values[h]!]);
    run.push([h, h < n ? 0 : values[n - 1]!]);
    out.push(run);
  }
  return out;
}

/** An SVG path through the points, level at each of them, so that it cannot overshoot. */
export function path(points: readonly Point[], x: (hour: number) => number, y: (value: number) => number): string {
  const at = (v: number) => +v.toFixed(2);
  return points.map(([h, v], i) => {
    if (!i) return `M${at(x(h))},${at(y(v))}`;
    const [g, u] = points[i - 1]!, middle = at((x(g) + x(h)) / 2);
    return `C${middle},${at(y(u))} ${middle},${at(y(v))} ${at(x(h))},${at(y(v))}`;
  }).join('');
}

/** The value of the curve that `path` draws through the points, at an hour; null outside them. */
export function valueAt(points: readonly Point[], hour: number): number | null {
  const i = points.findIndex(([h], k) => k > 0 && hour >= points[k - 1]![0] && hour <= h);
  if (i < 0) return null;
  const [g, u] = points[i - 1]!, [h, v] = points[i]!, m = (g + h) / 2;
  // Where along this piece the hour is reached; it only goes forward.
  let lo = 0, hi = 1;
  for (let n = 0; n < 30; n++) {
    const t = (lo + hi) / 2, s = 1 - t, x = s * s * s * g + 3 * s * s * t * m + 3 * s * t * t * m + t * t * t * h;
    if (x < hour) lo = t; else hi = t;
  }
  return u + (v - u) * lo * lo * (3 - 2 * lo);
}

/** A name on a chart: its middle in hours, its lower edge in values. */
export interface Spot { hour: number; value: number }

/**
 * Where the name of a curve can stand: just over it, as near its highest point
 * as it gets without lying on the other curve or on the name placed before.
 * `wide` in hours and `high` in values are what the name takes.
 */
export function spot(own: readonly number[], other: readonly number[] | null, taken: Spot | null, full: number, wide: number, high: number): Spot {
  const peak = Math.max(...own);
  let best: Spot = { hour: 12, value: full - high }, least = Infinity;
  for (let h = Math.ceil(wide / 2); h <= 24 - Math.ceil(wide / 2); h += 0.5) {
    const under = (xs: readonly number[]) => xs.slice(Math.max(0, Math.floor(h - wide / 2)), Math.min(24, Math.ceil(h + wide / 2)));
    const near = under(own), value = Math.min(Math.max(...near) + high * 0.3, full - high), across = other && under(other);
    let cost = (peak - near[near.length >> 1]!) / full;
    if (across && Math.max(...across) > value && Math.min(...across) < value + high) cost += 10;
    if (Math.max(...near) > value) cost += 20;
    if (taken && Math.abs(taken.hour - h) < wide && Math.abs(taken.value - value) < high) cost += 30;
    if (cost < least) { least = cost; best = { hour: h, value }; }
  }
  return best;
}
