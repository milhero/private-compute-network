# How the disk image looks, for dmgbuild. build.sh --dmg passes the app and this folder.
import os.path

app = defines["app"]  # noqa: F821
name = os.path.basename(app)

format = "ULFO"
files = [app]
symlinks = {"Applications": "/Applications"}
icon = os.path.join(app, "Contents", "Resources", "AppIcon.icns")

background = os.path.join(defines["folder"], "background.png")  # noqa: F821
window_rect = ((200, 200), (600, 360))
icon_locations = {name: (160, 170), "Applications": (440, 170)}
default_view = "icon-view"
icon_size = 112
text_size = 13
