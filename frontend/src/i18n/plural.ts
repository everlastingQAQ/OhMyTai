// Counted things in English: "1 app", "0 apps", "1,240 names". Chinese has no
// plural, so its catalogue entries need none of this.

export function plural(n: number, one: string, many: string): string {
  return `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`;
}
