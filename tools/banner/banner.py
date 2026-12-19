#!/usr/bin/env python3
"""Draws assets/banner.gif and assets/banner.png from assets/icons/256.png.

Needs Pillow and the Noto Sans Black and Bold fonts (override with FONT_BLACK and FONT_BOLD).
usage: python3 tools/banner/banner.py [outdir] [social]
"social" writes only banner-social.png, the last frame at 1280x640 (the size of a repository social preview).
"""
import math
import os
import sys

from PIL import Image, ImageDraw, ImageFilter, ImageFont

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
OUT = sys.argv[1] if len(sys.argv) > 1 else os.path.join(ROOT, "assets")
SOCIAL = "social" in sys.argv[2:]
W, H, S = 1280, 640 if SOCIAL else 420, 2
DY = (H - 420) // 2
FPS_MS = 40
FRAMES = 110

NAVY = (24, 38, 66)
GOLD = (232, 168, 28)
GOLD_DARK = (176, 120, 10)
SKY = (74, 196, 224)
PAPER = (250, 248, 240)
FONT_BLACK = os.environ.get("FONT_BLACK", "/usr/share/fonts/noto/NotoSans-Black.ttf")
FONT_BOLD = os.environ.get("FONT_BOLD", "/usr/share/fonts/noto/NotoSans-Bold.ttf")

gopher = Image.open(os.path.join(ROOT, "assets", "icons", "256.png")).convert("RGBA")
GS = 420 if SOCIAL else 330
gopher = gopher.resize((GS, GS), Image.LANCZOS)

title_font = ImageFont.truetype(FONT_BLACK, 86 * S)
sub_font = ImageFont.truetype(FONT_BOLD, 40 * S)
pct_font = ImageFont.truetype(FONT_BOLD, 26 * S)

TITLE = "goDownloader"
SUB_A, SUB_B, SUB_C = "Downloads at go", "D", "'s speed!"
TX = 520
BAR = (TX, 318 + DY, TX + 560, 340 + DY)


def ease_out(t):
    t = max(0.0, min(1.0, t))
    return 1 - (1 - t) ** 3


def background():
    img = Image.new("RGB", (W, H), PAPER)
    px = img.load()
    for y in range(H):
        k = max(0.0, 1 - y / (H * 0.9))
        for x in range(W):
            px[x, y] = tuple(int(PAPER[i] + (c - PAPER[i]) * 0.16 * k) for i, c in enumerate(SKY))
    d = ImageDraw.Draw(img)
    for y in range(8, H, 14):
        for x in range(8 + (y // 14 % 2) * 7, W, 14):
            d.point((x, y), fill=(224, 230, 232))
    return img


def bolt_points(x0, y0, x1, y1, seed):
    pts = [(x0, y0)]
    n = 7
    for i in range(1, n):
        t = i / n
        jitter = ((i * 37 + seed * 53) % 41 - 20) * 1.6
        pts.append((x0 + (x1 - x0) * t + jitter, y0 + (y1 - y0) * t))
    pts.append((x1, y1))
    return pts


def draw_bolt(layer, pts, alpha):
    d = ImageDraw.Draw(layer)
    p = [(x * S, y * S) for x, y in pts]
    d.line(p, fill=(255, 226, 120, int(110 * alpha)), width=26 * S, joint="curve")
    d.line(p, fill=(255, 214, 70, int(255 * alpha)), width=9 * S, joint="curve")
    d.line(p, fill=(255, 255, 240, int(255 * alpha)), width=3 * S, joint="curve")


def frame(i):
    base = background().convert("RGBA")
    over = Image.new("RGBA", (W * S, H * S), (0, 0, 0, 0))
    d = ImageDraw.Draw(over)

    walk = ease_out(i / 34)
    gx = int(-GS + (90 + GS) * walk)
    running = i < 34
    hop = abs(math.sin(i * 0.9)) * (22 if running else 0) * (1 - walk * 0.4)
    if not running:
        hop = abs(math.sin((i - 34) * 0.16)) * 3
    gy = int(H - GS + 14 - hop)
    strike = 38 <= i < 46
    fill_t = ease_out((i - 44) / 26)
    show_title = i >= 44
    if strike:
        alpha = 1.0 if i % 2 == 0 else 0.7
        draw_bolt(over, bolt_points(BAR[0] + 40 + (i - 38) * 6, -20, BAR[0] + 20, BAR[1] + 12, i), alpha)
    flash = 0.0
    if i in (38, 39):
        flash = 0.5 if i == 38 else 0.25

    d = ImageDraw.Draw(over)
    d.rounded_rectangle([v * S for v in BAR], radius=11 * S, fill=(214, 222, 228, 255))
    if show_title:
        w = int((BAR[2] - BAR[0]) * fill_t)
        if w > 0:
            d.rounded_rectangle([BAR[0] * S, BAR[1] * S, (BAR[0] + w) * S, BAR[3] * S], radius=11 * S, fill=GOLD + (255,))
            d.rounded_rectangle([BAR[0] * S, BAR[1] * S, (BAR[0] + w) * S, (BAR[1] + 8) * S], radius=11 * S, fill=(255, 205, 80, 255))
        pct = f"{int(fill_t * 100)}%"
        d.text(((BAR[2] + 14) * S, (BAR[1] - 8) * S), pct if fill_t < 1 else "100%", font=pct_font, fill=NAVY + (255,))

    reveal = ease_out((i - 44) / 26)
    if show_title and reveal > 0:
        tw = int(title_font.getlength(TITLE))
        mask = Image.new("L", over.size, 0)
        ImageDraw.Draw(mask).rectangle((TX * S, (80 + DY) * S, (TX + int((tw / S + 20) * reveal)) * S, (230 + DY) * S), fill=255)
        text = Image.new("RGBA", over.size, (0, 0, 0, 0))
        td = ImageDraw.Draw(text)
        td.text((TX * S, (100 + DY) * S), "go", font=title_font, fill=GOLD_DARK + (255,))
        gw = int(title_font.getlength("go"))
        td.text((TX * S + gw, (100 + DY) * S), TITLE[2:], font=title_font, fill=NAVY + (255,))
        over.paste(Image.composite(text, Image.new("RGBA", over.size, (0, 0, 0, 0)), mask), (0, 0), mask)

    sub_t = ease_out((i - 72) / 16)
    if sub_t > 0:
        sub = Image.new("RGBA", over.size, (0, 0, 0, 0))
        sd = ImageDraw.Draw(sub)
        x = TX * S
        y = (236 + DY + (1 - sub_t) * 14) * S
        for txt, col in ((SUB_A, NAVY), (SUB_B, GOLD_DARK), (SUB_C, NAVY)):
            sd.text((x, y), txt, font=sub_font, fill=col + (int(255 * sub_t),))
            x += int(sub_font.getlength(txt))
        over = Image.alpha_composite(over, sub)

    over = over.resize((W, H), Image.LANCZOS)
    out = Image.alpha_composite(base, over)
    out.alpha_composite(gopher, (gx, gy))
    if flash:
        out = Image.alpha_composite(out, Image.new("RGBA", (W, H), (255, 244, 200, int(255 * flash))))
    return out.convert("RGB")


def main():
    if SOCIAL:
        frame(FRAMES - 1).save(os.path.join(OUT, "banner-social.png"), optimize=True)
        return
    frames = [frame(i) for i in range(FRAMES)]
    frames[-1].save(os.path.join(OUT, "banner.png"), optimize=True)
    pal = frames[-1].quantize(colors=96, method=Image.Quantize.MEDIANCUT)
    quant = [f.quantize(palette=pal, dither=Image.Dither.NONE) for f in frames]
    durations = [FPS_MS] * FRAMES
    durations[-1] = 2600
    quant[0].save(os.path.join(OUT, "banner.gif"), save_all=True, append_images=quant[1:], duration=durations, loop=0, optimize=True, disposal=1)


if __name__ == "__main__":
    main()
