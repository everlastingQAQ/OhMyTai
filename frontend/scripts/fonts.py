"""Cut the headline font down to what the page shows. Run by hand, never by the build.

    python3 scripts/fonts.py <dir with ResourceHanRoundedCN-{Bold,Medium}.ttf>

Needs fontTools and brotli. Bold also sets app names in headlines, so it keeps
all of GB 2312. Medium only sets our own words and keeps its common half, so new
wording needs no new font. Anything else falls back to the system font.
"""
import math
import pathlib
import sys

from fontTools import subset
from fontTools.ttLib import TTFont
from fontTools.ttLib.tables._g_l_y_f import GlyphCoordinates

root = pathlib.Path(__file__).resolve().parent.parent
latin = {chr(c) for c in (*range(0x20, 0x7F), *range(0xA0, 0x180))} | set("–—·…“”‘’，。、：；？！（）％×　")


def contours_of(glyph):
    out, start = [], 0
    for end in glyph.endPtsOfContours:
        out.append([(glyph.coordinates[i][0], glyph.coordinates[i][1], int(glyph.flags[i] & 1)) for i in range(start, end + 1)])
        start = end + 1
    return out


def set_contours(glyph, contours):
    coords, flags, ends = [], [], []
    for contour in contours:
        for x, y, on in contour:
            coords.append((x, y))
            flags.append(on)
        ends.append(len(coords) - 1)
    glyph.coordinates = GlyphCoordinates(coords)
    glyph.flags = bytearray(flags)
    glyph.endPtsOfContours = ends
    glyph.numberOfContours = len(ends)
    glyph.recalcBounds(None)


def unround_joints(font, weight):
    """Undo corner rounding applied to smooth joints (A on, C off, D on) in latin glyphs."""
    reach = 37.0 if weight == "Bold" else 29.5
    cmap, glyf = font.getBestCmap(), font["glyf"]
    seen = set()
    for ch in latin:
        gn = cmap.get(ord(ch))
        if not gn or gn in seen:
            continue
        seen.add(gn)
        g = glyf[gn]
        if g.isComposite() or g.numberOfContours <= 0:
            continue
        contours, changed = contours_of(g), False
        out = []
        for p in contours:
            n = len(p)
            drop, flip = set(), set()
            for i in range(n):
                B, A, C, D, E = (p[(i + k) % n] for k in range(-2, 3))
                if not (A[2] and not C[2] and D[2] and not B[2] and not E[2]):
                    continue
                if i in drop or (i - 1) % n in drop or (i + 1) % n in drop:
                    continue
                d1, d2 = math.dist(A[:2], C[:2]), math.dist(C[:2], D[:2])
                turn = abs((math.degrees(math.atan2(D[1] - C[1], D[0] - C[0]) - math.atan2(C[1] - A[1], C[0] - A[0])) + 180) % 360 - 180)
                if abs(d1 - reach) <= 1.5 and abs(d2 - reach) <= 1.5 and turn < 4:
                    drop.update(((i - 1) % n, (i + 1) % n))
                    flip.add(i)
            if flip:
                changed = True
                out.append([(x, y, 1 if i in flip else on) for i, (x, y, on) in enumerate(p) if i not in drop])
            else:
                out.append(p)
        if changed:
            set_contours(g, out)


def mend_glyphs(font, weight):
    """Join split waist contours and undo rounded smooth joints in ResourceHanRoundedCN."""
    cmap, glyf = font.getBestCmap(), font["glyf"]
    if weight == "Bold":
        # Join the two bowls of '3' at the waist, matching '8' and Medium '3'.
        g = glyf[cmap[ord("3")]]
        c0, c1 = contours_of(g)
        set_contours(g, [c0[:20] + [(362, 433, 0)] + c1[3:18] + [(510, 492, 0), (444, 407, 0), (398, 390, 1), (387, 386, 0), (387, 382, 0)] + c0[24:]])
        # Split 'B' into outer outline and two closed counters, restoring the lower-bowl joint (604, 336).
        g = glyf[cmap[ord("B")]]
        (c0,) = contours_of(g)
        outer = c0[:12] + [(532, 401, 1), (524, 396, 0), (524, 388, 0), (534, 383, 1), (586, 360, 0), (604, 336, 1)] + c0[45:]
        lower = c0[29:39] + [(498, 330, 0)]
        upper = c0[15:26] + [(460, 439, 0)]
        set_contours(g, [outer, lower, upper])
    elif weight == "Medium":
        # Close the upper counter of 'B'; the lower counter (c0) is already clean.
        g = glyf[cmap[ord("B")]]
        c0, c1 = contours_of(g)
        outer = c1[7:27] + [(528, 412, 0), (492, 397, 1), (482, 393, 0), (482, 390, 0)]
        upper = c1[30:] + c1[:4] + [(471, 429, 0)]
        set_contours(g, [c0, outer, upper])
        # Close the gap between the tail and outer loop of '@'.
        g = glyf[cmap[ord("@")]]
        c0, c1, c2 = contours_of(g)
        outer = c2[1:] + [(557, 118, 1), (554, 126, 0), (551, 128, 0)] + c0[4:] + [c0[0], (606, 127, 0)]
        set_contours(g, [outer, c1])
        # Join the pinched upper and lower halves of '{' and '}'.
        g = glyf[cmap[ord("{")]]
        c0, c1 = contours_of(g)
        set_contours(g, [c0[9:] + c0[:8] + [(131, 277, 0)] + c1[2:35] + [(158, 316, 1), (149, 314, 0), (149, 310, 0), (158, 307, 1)]])
        g = glyf[cmap[ord("}")]]
        c0, c1 = contours_of(g)
        set_contours(g, [c0[15:] + c0[:14] + [(197, 307, 1), (206, 310, 0), (206, 314, 0), (197, 316, 1)] + c1[5:] + [c1[0], (225, 277, 0)]])
    unround_joints(font, weight)


def hanzi(last):
    return {bytes((hi, lo)).decode("gb2312", "ignore") for hi in range(0xB0, last + 1) for lo in range(0xA1, 0xFF)} - {""}


for weight, chars in (("Bold", latin | hanzi(0xF7)), ("Medium", latin | hanzi(0xD7))):
    font = TTFont(pathlib.Path(sys.argv[1]) / f"ResourceHanRoundedCN-{weight}.ttf", recalcTimestamp=False)
    mend_glyphs(font, weight)
    opts = subset.Options(hinting=False, layout_features=["kern"], name_IDs=[0, 1, 2, 3, 4, 5, 6, 13, 14], name_languages=[0x409])
    cut = subset.Subsetter(opts)
    cut.populate(text="".join(chars))
    cut.subset(font)
    # A cut font is a modified version, so it carries its own name (see OFL.txt).
    for rec in font["name"].names:
        if rec.nameID in (1, 3, 4, 6):
            sep = "-" if rec.nameID == 6 else " "
            rec.string = "OhMyTaiRound" + ("" if rec.nameID == 1 else sep + weight)
    font.flavor = "woff2"
    out = root / "src" / "fonts" / f"Round-{weight}.woff2"
    font.save(out)
    print(out.name, out.stat().st_size, "bytes")
