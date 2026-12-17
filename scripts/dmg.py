from PIL import Image, ImageDraw, ImageFont
img = Image.new('RGB', (640, 370), '#f4f6f1')
d = ImageDraw.Draw(img)
def label(y, s, size, color):
    font = ImageFont.truetype('/System/Library/Fonts/STHeiti Medium.ttc',size)
    d.text((320,y),s,font=font,anchor='mm',fill=color)
label(49,'安装课声',26,'#102820')
label(91,'将左侧的「课声」拖到右侧的「应用程序」文件夹',16,'#225745')
d.rounded_rectangle((280,175,360,219),radius=22,fill='#cced86')
d.line([(299,197),(339,197)],fill='#225745',width=4)
d.line([(329,186),(340,197),(329,208)],fill='#225745',width=4)
label(330,'安装完成后，请从「应用程序」打开课声',14,'#61706a')
background='build/install.png'
img.save(background)
files=[defines.get('app', 'build/universal/课声.app')]
symlinks={'Applications':'/Applications'}
icon_locations={'课声.app':(155,198),'Applications':(485,198)}
window_rect=((160,140),(640,370))
icon_size=104
text_size=14
format='UDZO'
show_status_bar=False
show_toolbar=False
show_pathbar=False
show_sidebar=False
