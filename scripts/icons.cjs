// Run from the repository root after installing @resvg/resvg-js in build/icon-tools.
const { Resvg } = require('../build/icon-tools/node_modules/@resvg/resvg-js')
const fs = require('node:fs')
const { execFileSync } = require('node:child_process')
const svg = fs.readFileSync('resources/icon.svg')
const dir = 'build/AppIcon.iconset'
fs.mkdirSync(dir, { recursive: true })
function render(size, file) {
  const renderer = new Resvg(svg, { fitTo: { mode: 'width', value: size } })
  fs.writeFileSync(file, renderer.render().asPng())
}
for (const size of [16, 32, 128, 256, 512]) {
  render(size, dir + '/icon_' + size + 'x' + size + '.png')
  render(2 * size, dir + '/icon_' + size + 'x' + size + '@2x.png')
}
render(1024, 'resources/icon.png')
render(128, 'frontend/favicon.png')
execFileSync('iconutil', ['-c', 'icns', dir, '-o', 'resources/macos/AppIcon.icns'])
