# 潮汐纸本

「潮汐纸本」是为 LectureWave 这套界面取的名字。视觉上借鉴日式木版画的套色、刻线和纸张肌理，也借鉴现代旅行海报的大色块与留白。

海浪呼应 LectureWave 中的 Wave，也像声音的起伏。折成小船的纸对应最终的文稿。日出版和月夜版使用相同的构图，切换外观时，地平线和纸船的位置保持稳定。阅读页的靛蓝时间轴和橙色书签沿用这组配色。

## 制作方式

两幅无文字的纸船版画由内置 imagegen 生成。macOS 应用将原图放在 `Contents/Resources`，Apple 芯片和 Intel 共用同一份。Windows 和独立运行的 Go 程序将原图嵌入可执行文件。窗口在运行时使用 MyGo 绘制文字、控件和动效，所有交互区域均独立于位图。

## 日出 · [resources/dawn.png](../resources/dawn.png)

```text
Use case: illustration-story
Create a single full-bleed art print as a landscape 3:2 background illustration for a finely made native audio transcription app. Only the artwork. An elegant, graphic, contemporary Japanese woodblock and Nordic illustrated travel poster of an endless indigo sea at coral sunrise. A single perfectly circular radiant vermilion orange sun in clear sky, center at 76% of canvas width and 36% height, diameter 24% of canvas height. A thin flat distant indigo headland at the right horizon, a few tiny gulls in flight near the sun. A charming small folded ivory origami paper boat, precise angular folds with warm orange underside, sailing on the deep blue swells in the LOWER MIDDLE right (around x62%, y71%). Dynamic and hypnotically beautiful curving swells like a sound waveform fill the bottom 40%, rising up right edge, in rich ultramarine, Prussian blue, cobalt, cornflower, dusty light blue and warm white foamy tips, many fine flowing parallel hand-engraved pale contour lines, fine flecked ink on tactile paper. Saturated color blocked, masterful confident shapes, lush intricate printmaking details, very legible silhouette. The sky is pale warm ivory with very subtle apricot glow on right, hints of thin pale peach clouds only near the far-right horizon. IMPORTANT leave the entire upper left area (x 0–55% and y 0–57%) as completely open, very light quiet ivory sky with just beautiful fine paper grain. Keep dramatic contrast and detail on the right and along bottom, harmoniously balanced asymmetry, edge-to-edge. Absolutely NO text, no lettering, no numbers, no symbols or stamps, no frames, no UI, no typography, no border, no watermark, no mockup, no people, no sailboat with mast, no other boats, no photorealism, no 3D.
```

## 月夜 · [resources/nocturne.png](../resources/nocturne.png)

以日出版画作为编辑输入。

```text
Use case: style-transfer
Image 1 is the edit target. Make the matching NIGHT edition of this very same poster, with identical layout and linework, same ratio. Keep the art print, origami boat, same sun position and size, same waves with intricate etched lines, sea foam and handmade print paper grain. Change daylight to a very deep inky midnight-blue sky, with an understated royal-blue glow at the horizon near the right edge. Replace the orange circular sun with a perfectly round full pale buttery gold moon with sparse delicate vintage print texture (NOT photoreal). A very subtle scattering of tiny pale-gold pinprick stars mostly to the right of the sky. One tiny delicate shooting star streaking toward the moon in the upper right. Leave the entire upper-left sky area x0–55%, y0–55% completely open quiet, almost solid evenly dark navy ink so that pale text will be legible later. Beautiful rich lapis lazuli and violet navy waves with thin silvery and glinting golden engraved lines in their crests, a little shimmering reflection of liquid gold on the water from the moon. The ivory little paper boat must stay a legible focus with vermilion orange underside as before. Edge-to-edge original artwork, no lettering, stamps, text,/UI, frames, borders or watermark.
```

应用图标使用手写的 [SVG](../resources/icon.svg) 及 Go 图标构建脚本。界面内的线框图标由 Go 中的矢量路径生成。
