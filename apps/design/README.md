# Design values and logo

The desktop apps and the pages of `pcn ui` take every color, radius, spacing and font size from
`tokens.json`.

- `tokens.json`: surfaces and text for light and dark, the eight accent colors, the device
  palette (sent between devices by name, so each theme gets its own value), the meaning colors
  (done, failed, waiting, paused), radii, spacing, font sizes and the three font scales.
- `make tokens` (or `go run ./apps/design/cmd/tokens`) writes
  `apps/windows/PCN.Core/Design/Tokens.g.cs`, `apps/macos/Sources/PCNKit/Tokens.swift` and
  `internal/ui/web/tokens.css`.
  `go test ./apps/design/...` fails while they do not match the JSON file.

## Logo

The mark is this computer in the middle with four devices on a broken ring.

- `logo/app-dark.svg`, `logo/app-light.svg`: the app icon on its tile, for the taskbar, Dock,
  Start menu and installer. The apps use the dark one.
- `logo/small-hollow.svg`, `logo/small-filled.svg`: the 16-unit mark for the Windows tray, the
  Windows title bar and the Mac menu bar, with `{fg}` and `{screen}` filled in per use.

`swift apps/design/make-icons.swift`, run on macOS from the repository root, renders all icons
from these templates and the colors in `tokens.json`: the Windows `.ico` files (app icon, and a
tray icon per state and taskbar color, the computing one per accent color), the Mac `AppIcon.icns`
and the menu bar template images. The results are committed, so building the apps needs nothing
of this.
