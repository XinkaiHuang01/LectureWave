"""Finder draws both names and icons. Only the directional cue is artwork."""
from PIL import Image, ImageDraw

width, height = 600, 288
background = 'build/drag.png'
for scale, target in [(1, background), (2, 'build/drag@2x.png')]:
    # Supersample the strokes, then let dmgbuild assemble a multi-resolution TIFF.
    unit = scale * 4
    image = Image.new('RGB', (width * unit, height * unit), 'white')
    draw = ImageDraw.Draw(image)
    def stroke(points, color, thickness):
        coords = [(x * unit, y * unit) for x, y in points]
        draw.line(coords, fill=color, width=thickness * unit, joint='curve')
        r = thickness * unit // 2
        for x, y in coords:
            draw.ellipse((x-r, y-r, x+r, y+r), fill=color)
    for i, length in enumerate([6, 14, 26, 12, 36, 20, 8]):
        x = 250 + i * 7
        stroke([(x, 128-length//2), (x, 128+length//2)], '#80b79b', 3)
    stroke([(301, 128), (348, 128)], '#27634e', 5)
    stroke([(333, 113), (348, 128), (333, 143)], '#27634e', 5)
    image.resize((width * scale, height * scale), Image.Resampling.LANCZOS).save(target, dpi=(72*scale, 72*scale))

files = [defines.get('app', 'build/universal/LectureWave.app')]
symlinks = {'Applications': '/Applications'}
icon_locations = {'LectureWave.app': (144, 128), 'Applications': (456, 128)}
window_rect = ((160, 140), (width, height))
icon = 'resources/macos/AppIcon.icns'
icon_size = 112
text_size = 13
format = 'UDZO'
show_status_bar = show_toolbar = show_pathbar = show_sidebar = False
