#!/usr/bin/env python3
"""Put captions above the captures and stage them for the store uploads.

    scripts/screenshots/frame.py iphone|ipad|android

Reads build/screenshots/captures/<platform>/0N_*.png from capture.sh and writes
store-sized images (the capture's own size) to fastlane/screenshots/en-US/ for
the App Store or fastlane/metadata/android/en-US/images/phoneScreenshots/ for
Google Play. Needs Pillow and the JetBrains Mono font (set FONT to its .ttf path if it is not found).
"""

import argparse
import json
import os
import subprocess
from pathlib import Path

from PIL import Image, ImageDraw, ImageFilter, ImageFont

BACKGROUND = "#0b0f14"
ACCENT = "#10b981"
TEXT = "#e5e7eb"
BORDER = "#273142"


def find_font():
    if os.environ.get("FONT"):
        return os.environ["FONT"]
    try:
        path = subprocess.run(["fc-match", "-f", "%{file}", "JetBrains Mono:style=Bold"],
                              capture_output=True, text=True, check=True).stdout
        if "JetBrains" in path:
            return path
    except (OSError, subprocess.CalledProcessError):
        pass
    for path in Path.home().glob("Library/Fonts/JetBrainsMono*.ttf"):
        return str(path)
    raise SystemExit("JetBrains Mono not found: set FONT to its .ttf file")


def render(source, destination, caption, font_path):
    with Image.open(source) as capture:
        capture = capture.convert("RGB")
    width, height = capture.size
    canvas = Image.new("RGB", capture.size, BACKGROUND)
    draw = ImageDraw.Draw(canvas)
    landscape = width > height
    unit = min(width, height)

    # A soft accent glow behind the headline.
    glow = Image.new("RGBA", canvas.size)
    ImageDraw.Draw(glow).ellipse((width * 0.15, -height * 0.12, width * 0.85, height * 0.2), fill=(16, 185, 129, 40))
    glow = glow.filter(ImageFilter.GaussianBlur(unit * 0.08))
    canvas = Image.alpha_composite(canvas.convert("RGBA"), glow).convert("RGB")
    draw = ImageDraw.Draw(canvas)

    keyword_font = ImageFont.truetype(font_path, round(unit * 0.032))
    size = round(unit * (0.06 if landscape else 0.072))
    while True:
        title_font = ImageFont.truetype(font_path, size)
        box = draw.multiline_textbbox((0, 0), caption["title"], font=title_font, spacing=size // 4, align="center")
        if box[2] - box[0] <= width * 0.88:
            break
        size -= 1
    draw.text((width / 2, height * 0.045), caption["keyword"], font=keyword_font, fill=ACCENT, anchor="mt")
    draw.multiline_text(((width - (box[2] - box[0])) / 2 - box[0], height * 0.085 - box[1]),
                        caption["title"], font=title_font, fill=TEXT, align="center", spacing=size // 4)

    # The whole capture, scaled down, with rounded corners and a shadow.
    top = height * 0.085 + (box[3] - box[1]) + height * 0.04
    scale = min(width * 0.88 / width, (height * 0.97 - top) / height)
    panel = capture.resize((round(width * scale), round(height * scale)), Image.Resampling.LANCZOS)
    x, y = (width - panel.width) // 2, round(top)
    radius = round(unit * 0.035)
    shadow = Image.new("RGBA", canvas.size)
    ImageDraw.Draw(shadow).rounded_rectangle((x, y + unit * 0.01, x + panel.width, y + panel.height + unit * 0.01),
                                             radius, fill=(0, 0, 0, 160))
    shadow = shadow.filter(ImageFilter.GaussianBlur(unit * 0.025))
    canvas = Image.alpha_composite(canvas.convert("RGBA"), shadow).convert("RGB")
    mask = Image.new("L", panel.size)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, panel.width - 1, panel.height - 1), radius, fill=255)
    canvas.paste(panel, (x, y), mask)
    ImageDraw.Draw(canvas).rounded_rectangle((x, y, x + panel.width - 1, y + panel.height - 1), radius,
                                             outline=BORDER, width=max(2, round(unit * 0.002)))
    destination.parent.mkdir(parents=True, exist_ok=True)
    canvas.save(destination)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("platform", choices=("iphone", "ipad", "android"))
    args = parser.parse_args()
    here = Path(__file__).resolve().parent
    repo = here.parent.parent
    captions = json.loads((here / "captions.json").read_text())
    source_dir = repo / "build/screenshots/captures" / args.platform
    missing = [key for key in captions if not (source_dir / f"{key}.png").exists()]
    if missing:
        parser.error(f"missing captures in {source_dir}: {', '.join(missing)}; run capture.sh {args.platform}")

    if args.platform == "android":
        output, prefix = repo / "fastlane/metadata/android/en-US/images/phoneScreenshots", ""
    else:
        output = repo / "fastlane/screenshots/en-US"
        prefix = "iPad-" if args.platform == "ipad" else "iPhone-"
    font = find_font()
    rendered = []
    for index, (key, caption) in enumerate(captions.items(), 1):
        framed = source_dir / f"{key}_framed.png"
        render(source_dir / f"{key}.png", framed, caption, font)
        rendered.append((framed, output / f"{prefix}{index}.png"))

    # Replace this device family's images only after the whole set rendered.
    output.mkdir(parents=True, exist_ok=True)
    for old in output.glob(f"{prefix}*.png" if prefix else "*.png"):
        old.unlink()
    for framed, destination in rendered:
        destination.write_bytes(framed.read_bytes())
        print(destination.relative_to(repo))


if __name__ == "__main__":
    main()
