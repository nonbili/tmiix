#!/usr/bin/env python3
"""Make the Google Play icon (512x512) and feature graphic (1024x500).

    scripts/screenshots/play-graphics.py

Reads build/appicon.png and writes icon.png and featureGraphic.png to
fastlane/metadata/android/en-US/images/. Needs Pillow and JetBrains Mono.
"""

from pathlib import Path

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

from frame import ACCENT, TEXT, find_font


def main():
    repo = Path(__file__).resolve().parent.parent.parent
    icon = Image.open(repo / "build/appicon.png").convert("RGB")
    output = repo / "fastlane/metadata/android/en-US/images"
    output.mkdir(parents=True, exist_ok=True)

    icon.resize((512, 512), Image.LANCZOS).save(output / "icon.png")

    # Play crops nothing from the feature graphic but may overlay a play
    # button in the middle, so keep the text to the right of the centre.
    width, height = 1024, 500
    # Black, like the icon's own background, with a soft green glow behind it.
    graphic = Image.new("RGB", (width, height), "black")
    ImageDraw.Draw(graphic).ellipse((60, 40, 420, 460), fill="#0c3326")
    graphic = graphic.filter(ImageFilter.GaussianBlur(90))
    size = 340
    # "Lighter" keeps the glow where the icon is black, so no square shows.
    box = (70, (height - size) // 2, 70 + size, (height + size) // 2)
    behind = graphic.crop(box)
    graphic.paste(ImageChops.lighter(behind, icon.resize((size, size), Image.LANCZOS)), box[:2])

    font = find_font()
    draw = ImageDraw.Draw(graphic)
    left = 470
    draw.text((left, 150), "Tmiix", font=ImageFont.truetype(font, 88), fill=TEXT)
    tagline = ImageFont.truetype(font, 34)
    draw.text((left, 268), "tmux over SSH", font=tagline, fill=ACCENT)
    draw.text((left, 316), "on your phone", font=tagline, fill=TEXT)
    graphic.save(output / "featureGraphic.png")

    for name in ("icon.png", "featureGraphic.png"):
        print((output / name).relative_to(repo))


if __name__ == "__main__":
    main()
