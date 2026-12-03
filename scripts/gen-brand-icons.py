#!/usr/bin/env python3
"""Generate multi-size OHLao Ops brand icons for Windows desktop (.ico) and web assets."""

from __future__ import annotations

import io
import pathlib
import struct
from PIL import Image, ImageDraw, ImageFilter

ROOT = pathlib.Path(__file__).resolve().parent.parent
DESKTOP_ICO = ROOT / "cmd" / "desktop" / "app.ico"
DESKTOP_ICNS = ROOT / "cmd" / "desktop" / "AppIcon.icns"
PUBLIC_DIR = ROOT / "frontend" / "public"


def render_brand_master(size: int = 1024, dark_variant: bool = True) -> Image.Image:
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    pad = int(size * 0.055)
    radius = int(size * 0.225)
    box = (pad, pad, size - pad, size - pad)

    # 1. Rounded shield base gradient (obsidian navy-gold or glacier light)
    grad = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    px = grad.load()
    for y in range(size):
        ty = y / (size - 1)
        for x in range(size):
            tx = x / (size - 1)
            mix = 0.65 * ty + 0.35 * tx
            if dark_variant:
                r = int(16 + (9 - 16) * mix)
                g = int(20 + (12 - 20) * mix)
                b = int(34 + (20 - 34) * mix)
                # subtle warm obsidian tint toward bottom-right
                r = min(255, int(r + 14 * (tx * ty)))
                g = min(255, int(g + 8 * (tx * ty)))
                px[x, y] = (r, g, b, 255)
            else:
                r = int(242 + (223 - 242) * mix)
                g = int(248 + (236 - 248) * mix)
                b = int(255 + (252 - 255) * mix)
                px[x, y] = (r, g, b, 255)

    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).rounded_rectangle(box, radius=radius, fill=255)
    base = Image.composite(grad, img, mask)

    # 2. Ambient liquid-glass glows (glacier blue top-left, champagne gold bottom-right)
    glow = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    gdraw = ImageDraw.Draw(glow)
    if dark_variant:
        gdraw.ellipse((int(size * 0.05), int(size * 0.02), int(size * 0.68), int(size * 0.64)), fill=(37, 134, 245, 76))
        gdraw.ellipse((int(size * 0.36), int(size * 0.38), int(size * 0.96), int(size * 0.96)), fill=(226, 190, 104, 72))
    else:
        gdraw.ellipse((int(size * 0.05), int(size * 0.02), int(size * 0.68), int(size * 0.64)), fill=(14, 99, 229, 44))
        gdraw.ellipse((int(size * 0.38), int(size * 0.42), int(size * 0.95), int(size * 0.96)), fill=(217, 158, 42, 42))
    glow = glow.filter(ImageFilter.GaussianBlur(radius=int(size * 0.09)))
    base = Image.alpha_composite(base, Image.composite(glow, Image.new("RGBA", (size, size), (0, 0, 0, 0)), mask))

    # 3. Inner glass bevel border
    border_layer = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    bdraw = ImageDraw.Draw(border_layer)
    outer_stroke = (226, 190, 104, 185) if dark_variant else (14, 99, 229, 150)
    inner_stroke = (255, 255, 255, 58) if dark_variant else (255, 255, 255, 220)
    bdraw.rounded_rectangle(box, radius=radius, outline=outer_stroke, width=max(4, int(size * 0.02)))
    inner_pad = pad + int(size * 0.018)
    bdraw.rounded_rectangle(
        (inner_pad, inner_pad, size - inner_pad, size - inner_pad),
        radius=max(8, radius - int(size * 0.018)),
        outline=inner_stroke,
        width=max(2, int(size * 0.008)),
    )
    base = Image.alpha_composite(base, border_layer)

    # 4. Crisp OPS orbital ring + telemetry pulse waveform
    glyph = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    pdraw = ImageDraw.Draw(glyph)

    cx, cy = size * 0.5, size * 0.5
    ring_r = size * 0.275
    ring_box = (cx - ring_r, cy - ring_r, cx + ring_r, cy + ring_r)
    ring_color = (226, 190, 104, 240) if dark_variant else (14, 99, 229, 240)
    arc_color = (92, 178, 255, 235) if dark_variant else (14, 165, 233, 235)
    ring_w = max(8, int(size * 0.048))

    # Segmented orbital ring (upper gold arc + lower glacier blue arc)
    pdraw.arc(ring_box, start=205, end=350, fill=ring_color, width=ring_w)
    pdraw.arc(ring_box, start=25, end=170, fill=arc_color, width=ring_w)

    # Telemetry pulse line cutting across center
    pulse_pts = [
        (size * 0.19, size * 0.54),
        (size * 0.34, size * 0.54),
        (size * 0.43, size * 0.34),
        (size * 0.55, size * 0.67),
        (size * 0.65, size * 0.45),
        (size * 0.81, size * 0.45),
    ]
    pulse_glow = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    ImageDraw.Draw(pulse_glow).line(pulse_pts, fill=(92, 178, 255, 135) if dark_variant else (14, 99, 229, 90), width=max(12, int(size * 0.075)), joint="curve")
    pulse_glow = pulse_glow.filter(ImageFilter.GaussianBlur(radius=int(size * 0.022)))
    glyph = Image.alpha_composite(glyph, pulse_glow)

    pdraw = ImageDraw.Draw(glyph)
    line_color = (248, 232, 184, 255) if dark_variant else (15, 23, 42, 245)
    pdraw.line(pulse_pts, fill=line_color, width=max(8, int(size * 0.044)), joint="curve")

    # End & peak nodes
    node_r = size * 0.036
    for nx, ny, ncol in [
        (size * 0.19, size * 0.54, arc_color),
        (size * 0.81, size * 0.45, ring_color),
    ]:
        pdraw.ellipse((nx - node_r, ny - node_r, nx + node_r, ny + node_r), fill=ncol)

    return Image.alpha_composite(base, glyph)


def build_svg() -> str:
    return """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256">
  <defs>
    <linearGradient id="bg" x1="0%" y1="0%" x2="100%" y2="100%">
      <stop offset="0%" stop-color="#101422"/>
      <stop offset="100%" stop-color="#090c14"/>
    </linearGradient>
    <linearGradient id="gold" x1="0%" y1="0%" x2="100%" y2="100%">
      <stop offset="0%" stop-color="#f4d98c"/>
      <stop offset="100%" stop-color="#e2be68"/>
    </linearGradient>
    <linearGradient id="sky" x1="0%" y1="0%" x2="100%" y2="100%">
      <stop offset="0%" stop-color="#5cb2ff"/>
      <stop offset="100%" stop-color="#0e63e5"/>
    </linearGradient>
  </defs>
  <rect x="14" y="14" width="228" height="228" rx="56" fill="url(#bg)" stroke="url(#gold)" stroke-width="5"/>
  <rect x="20" y="20" width="216" height="216" rx="50" fill="none" stroke="#ffffff" stroke-opacity="0.16" stroke-width="2"/>
  <path d="M 62 104 A 70 70 0 0 1 197 115" fill="none" stroke="url(#gold)" stroke-width="12" stroke-linecap="round"/>
  <path d="M 191 157 A 70 70 0 0 1 64 140" fill="none" stroke="url(#sky)" stroke-width="12" stroke-linecap="round"/>
  <polyline points="49,138 87,138 110,87 141,171 166,115 207,115" fill="none" stroke="#f8e8b8" stroke-width="11" stroke-linecap="round" stroke-linejoin="round"/>
  <circle cx="49" cy="138" r="9" fill="#5cb2ff"/>
  <circle cx="207" cy="115" r="9" fill="#e2be68"/>
</svg>
"""


def save_icns(master: Image.Image, dest: pathlib.Path) -> None:
    """Write a standard macOS .icns container with PNG-encoded ic07..ic10 chunks."""
    entries = [
        (b"ic07", 128),
        (b"ic08", 256),
        (b"ic09", 512),
        (b"ic10", 1024),
    ]
    chunks: list[bytes] = []
    for ostype, dim in entries:
        resized = master if dim == master.width else master.resize((dim, dim), Image.Resampling.LANCZOS)
        buf = io.BytesIO()
        resized.save(buf, format="PNG")
        png_data = buf.getvalue()
        chunks.append(struct.pack(">4sI", ostype, 8 + len(png_data)) + png_data)
    body = b"".join(chunks)
    dest.write_bytes(b"icns" + struct.pack(">I", 8 + len(body)) + body)


def main() -> int:
    DESKTOP_ICO.parent.mkdir(parents=True, exist_ok=True)
    PUBLIC_DIR.mkdir(parents=True, exist_ok=True)

    dark_master = render_brand_master(1024, dark_variant=True)
    light_master = render_brand_master(1024, dark_variant=False)

    ico_sizes = [(16, 16), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)]
    dark_master.save(DESKTOP_ICO, format="ICO", sizes=ico_sizes)
    save_icns(dark_master, DESKTOP_ICNS)
    dark_master.save(PUBLIC_DIR / "favicon.ico", format="ICO", sizes=[(16, 16), (32, 32), (48, 48)])

    dark_master.resize((32, 32), Image.Resampling.LANCZOS).save(PUBLIC_DIR / "icon-dark-32x32.png", format="PNG")
    light_master.resize((32, 32), Image.Resampling.LANCZOS).save(PUBLIC_DIR / "icon-light-32x32.png", format="PNG")
    dark_master.resize((180, 180), Image.Resampling.LANCZOS).save(PUBLIC_DIR / "apple-icon.png", format="PNG")
    dark_master.resize((192, 192), Image.Resampling.LANCZOS).save(PUBLIC_DIR / "icon-192.png", format="PNG")
    dark_master.resize((512, 512), Image.Resampling.LANCZOS).save(PUBLIC_DIR / "icon-512.png", format="PNG")
    (PUBLIC_DIR / "icon.svg").write_text(build_svg(), encoding="utf-8")

    print(f"Generated {DESKTOP_ICO}, {DESKTOP_ICNS} and web/iOS brand assets in {PUBLIC_DIR}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
