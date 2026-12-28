// The ground a site's icon lies on. The icon itself says which, whatever the
// theme of the page or the browser: a light one, unless nearly all one sees of
// the icon is light too and would be lost there.

/** The least each of red, green and blue of a light pixel; a pale colour has one below. */
const LIGHT = 200;
/** How much of what is seen has to be light for a dark ground. */
const NEARLY_ALL = 0.9;

/** `rgba`: the picture's pixels, four bytes each. Each counts as far as it is seen. */
export function needsDark(rgba: ArrayLike<number>): boolean {
  let seen = 0, light = 0;
  for (let i = 0; i < rgba.length; i += 4) {
    const alpha = rgba[i + 3]!;
    seen += alpha;
    if (Math.min(rgba[i]!, rgba[i + 1]!, rgba[i + 2]!) >= LIGHT) light += alpha;
  }
  return seen > 0 && light >= seen * NEARLY_ALL;
}

const dark = new Set<string>();
export const onDark = (src: string): boolean => dark.has(src);

/** Looks at a picture before it is first shown, so that no tile changes its ground under the eye. */
export async function judge(src: string): Promise<void> {
  try {
    const img = new Image();
    img.src = src;
    await img.decode();
    const canvas = document.createElement('canvas');
    canvas.width = img.naturalWidth;
    canvas.height = img.naturalHeight;
    const pen = canvas.getContext('2d')!;
    pen.drawImage(img, 0, 0);
    if (needsDark(pen.getImageData(0, 0, canvas.width, canvas.height).data)) dark.add(src);
  } catch {
    // One that does not decode gives way to the letter when it is shown.
  }
}
