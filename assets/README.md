# Assets

The project icon: a chat bubble with a shield and check. It says "messages, behind guardrails", and is drawn to sit with proton-mail-mcp's (an envelope with the same shield) as a family from codeby.se.

It deliberately uses neither Signal's logo, its blue (`#3a76f0`) nor its bubble shape: signal-mcp is not made by or affiliated with Signal, and "Signal" is the Signal Technology Foundation's trademark.

| File | Use |
|---|---|
| `icon.svg` | The source. Edit this one |
| `png/icon-<size>.png` | 16 to 512 px, transparent background: web pages, README, social preview |
| `icon.ico` | Windows (16 to 256 px): for the exe files, the installer, shortcuts and the uninstall entry |

The PNGs and `icon.ico` are drawn from `icon.svg` by Microsoft Edge in headless mode, so no image library is needed. After changing the SVG, on Windows:

```powershell
./tools/genicons.ps1
```

## Colour theme

Teal for messages and conversation, violet for the guardrails (the shield, and the colour proton-mail-mcp uses for its brand).

| Role | Light | Dark | Used for |
|---|---|---|---|
| Brand (teal) | `#08767c` | `#3fd5c2` | Links, primary buttons, headings accents |
| Brand, light end | `#2cc9b5` | `#2cc9b5` | Gradients (bubble top-left) |
| Guard (violet) | `#5236c9` | `#a08cff` | Safety and guardrail elements, the shield |
| Guard, light end | `#7c62f0` | `#7c62f0` | Gradients (shield top) |
| Background | `#ffffff` | `#0f1416` | Page |
| Background, alternate | `#f3f8f8` | `#151c1e` | Alternate sections |
| Card | `#ffffff` | `#1a2326` | Cards |
| Line | `#dfe9ea` | `#273235` | Borders |
| Text | `#132022` | `#eef5f5` | Body text |
| Text, secondary | `#4e6064` | `#9fb3b6` | Captions, secondary text |
| Warning | `#b45309` | `#f2b25c` | "Not yet", "planned" badges |

The text colours meet WCAG AA (4.5:1) on their backgrounds; the brand teal `#08767c` is 5.4:1 on white and 5.0:1 on the alternate background, and white on it (buttons) is 5.4:1.
