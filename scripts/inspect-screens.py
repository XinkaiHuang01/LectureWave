"""Open native PNG captures in an isolated Chrome process at their exact size.

Usage: python scripts/inspect-screens.py build/views build/inspection
After it runs, inspect the browser screenshots visually. This only checks that
Chrome can show each capture with no resizing, clipping or scroll bars.
"""

import argparse
from pathlib import Path

from PIL import Image, ImageChops
from playwright.sync_api import sync_playwright


def inspect(source, destination, patterns, headed=False):
    if source.resolve() == destination.resolve():
        raise ValueError("Choose a separate directory for the browser output")
    files = sorted(
        {
            path
            for pat in patterns
            for path in source.glob(pat)
            if path.is_file() and path.suffix.lower() == ".png"
        }
    )
    if not files:
        raise ValueError("No native screenshots found")
    if len({p.name for p in files}) != len(files) or any(
        p.resolve() == (destination / p.name).resolve() for p in files
    ):
        raise ValueError("Choose distinct input files and output paths")
    destination.mkdir(parents=True, exist_ok=True, mode=0o700)
    with sync_playwright() as runner:
        browser = runner.chromium.launch(
            channel="chrome",
            headless=not headed,
            args=[
                "--run-all-compositor-stages-before-draw",
                "--disable-gpu",
                "--force-color-profile=srgb",
            ],
        )
        print("Google Chrome", browser.version, "headed" if headed else "headless")
        context = browser.new_context(device_scale_factor=1, offline=True)
        for png in files:
            with Image.open(png) as native:
                width, height = native.size
                reference = native.convert("RGB")
            # Isolate each capture from the previous page's compositor.
            page = context.new_page()
            page.set_viewport_size({"width": width, "height": height})
            page.goto(png.resolve().as_uri(), wait_until="load")
            image = page.locator("img")
            image.wait_for(state="visible")
            bounds = image.bounding_box()
            if bounds != dict(x=0, y=0, width=width, height=height):
                raise RuntimeError(f"{png.name} displayed at {bounds}")
            output = destination / png.name
            page.screenshot(path=output, scale="css", full_page=True)
            page.close()
            with Image.open(output) as capture:
                if capture.size != reference.size or ImageChops.difference(
                    reference, capture.convert("RGB")
                ).getbbox():
                    raise RuntimeError(f"Chrome pixels differ from the original {png.name}")
        browser.close()
    print("Opened", len(files), "native screenshots at 1:1 in Chrome")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("destination", type=Path)
    parser.add_argument("pattern", nargs="*", default=["*.png"])
    parser.add_argument("--headed", action="store_true", help="Show the Chrome window")
    args = parser.parse_args()
    inspect(args.source, args.destination, args.pattern, args.headed)
