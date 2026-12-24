# Design values and logo

The desktop apps and the pages of `pcn ui` take every color, radius, spacing and font size from
`tokens.json`.

- `tokens.json`: surfaces, lines and the two tones of text for light and dark, the one accent, the
  colors with a meaning (failed, needs attention, done), radii, spacing, font sizes and the three
  font scales.
- `make tokens` (or `go run ./apps/design/cmd/tokens`) writes
  `apps/windows/PCN.Core/Design/Tokens.g.cs`, `apps/macos/Sources/PCNKit/Tokens.swift` and
  `internal/ui/web/tokens.css`.
  `go test ./apps/design/...` fails while they do not match the JSON file.

Color is for what happens: the accent marks what computes and the main button, red what failed, amber what
is out of the ordinary. Devices and projects have no colors of their own. A state always has a shape as
well, so that nobody needs to tell colors apart.

## Logo

The logo is a ring with an opening: the network, the hub in its middle, and a computer that joins it.

`make icons` (or `go run ./apps/design/cmd/icons`) draws it and writes every icon file of the project: the app
icon for Windows (`.ico`) and the Mac (`.icns`), the icons of the Windows tray and the Mac menu bar, the SVG
of the web pages, the MCP server and this folder, and the pictures for Home Assistant. Small sizes have
stronger parts, not a scaled down picture. The files are committed, so building the apps needs none of this;
`go test ./apps/design/...` fails while they do not match the drawing in `icons/mark.go`.

In the tray and the menu bar the ring stands alone and tells the state: the hub and the computer in the accent
while something computes (filled instead of hollow in the menu bar, which has no colors), two bars while paused,
an exclamation mark when something is wrong.
