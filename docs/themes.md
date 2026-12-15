# Themes

The default look is dark and lives in `app/frontend/theme.css` (every colour, spacing, radius, font and size is a CSS variable). `style.css` only uses those variables, and icons are inline SVG coloured by variables, so a theme can restyle everything.

## Where themes come from
- **Built in**: `Netwatch` (amber terminal panels) and `Arasaka` (red holographic panels), both cyberpunk looks made of variables plus a few cheap rules (chamfered corners with `clip-path`, flat borders and small glows, no filters, no animation, no remote fonts), `ctOS` (monochrome city grid, thin white wires, diamond nodes, cyan markers), `Cyberpunk` (hack deck HUD: oxblood to midnight, cyan text, coral frames, barcodes), `Obsidian` (violet and slate, serif headings, soft corners), `Glass` (see below), `Dark (default)` (the base stylesheet) and `Classic Light` (`app/frontend/themes/light.css`, the look of the original JDownloader 2).
- **User themes**: `<config dir>/themes/<id>.css` (config dir: `~/.config/godownloader` on Linux, override with `GODL_CONFIG`). Settings, User Interface, lists them, switches between them live, and can add, edit and delete them: paste CSS, load a file, or start from the template (the full variable list). The choice is stored as `theme` in `settings.json`.
- **Custom CSS**: `<config dir>/custom.css`, applied on top of the chosen theme for small personal tweaks.

## Writing a theme
A theme is one CSS file. Optional metadata goes in the first comment:

```css
/* name: Ocean
   author: me
   description: Deep blue. */
:root {
  --color-window: #001428;
  --color-accent: #35a7ff;
}
#toolbar { border-bottom: 3px solid var(--color-accent); }
```

Rules:
- It is applied after the base stylesheet, so any rule may override anything, not only variables.
- `@import`, `url(http...)`, `url(//...)`, `javascript:`, `expression(` and `<script`/`</style` are rejected, and the page's Content-Security-Policy blocks remote images, fonts and scripts anyway. Use `data:` URLs for images or fonts.
- Maximum 512 KB. The id is letters, digits, dot, dash, underscore.
- `html[data-theme="<id>"]` is set, so rules can be scoped to one theme (the default has `dark`).

## Variables (see the template in the UI for the current full list)
Fonts: `--font-ui`, `--font-mono`, `--font-size`, `--font-size-small`, `--font-size-title`. Spacing: `--space-1` to `--space-5`. Radii: `--radius-1`, `--radius-2`. Colors: `--color-window`, `--color-surface`, `--color-surface-alt`, `--color-header`, `--color-header-text`, `--color-text`, `--color-text-muted`, `--color-text-disabled`, `--color-border`, `--color-border-strong`, `--color-button`, `--color-button-hover`, `--color-button-active`, `--color-tab`, `--color-tab-active`, `--color-row-hover`, `--color-row-selected`, `--color-package-row`, `--color-accent`, `--color-accent-text`, `--color-success`, `--color-warning`, `--color-danger`, `--color-progress-track`, `--color-progress-fill`, `--color-progress-done`, `--color-menu-bg`, `--color-menu-hover`, `--color-overlay`, icons: `--color-icon`, `--color-icon-accent`, `--color-icon-danger`, `--color-icon-ok`, `--color-icon-paper`, `--color-icon-folder`, `--color-icon-folder-stroke`. Shadows: `--shadow-menu`, `--shadow-dialog`. Sizes: `--menubar-height`, `--toolbar-height`, `--tab-height`, `--row-height`, `--header-height`, `--bottombar-height`, `--statusbar-height`. `color-scheme` is a variable too (`--color-scheme` is not needed, set `color-scheme` on `:root`).

## Stable selectors for deeper changes
`body`, `#menubar`, `.menu-title`, `.menu`, `.menu-item`, `#toolbar`, `.tb` (and `.tb.pressed`), `#tabs`, `.tab` (`.active`), `#main`, `.panel`, `.table-wrap`, `table`, `th`, `tr.row` (`.package`, `.link`, `.selected`), `td.name`, `.bar` (`.done`, inner `i`), `.overview`, `.overview-grid`, `.bottombar`, `#statusbar`, `.views`, `.settings-nav`, `.cat`, `.settings-body`, `dialog`, `.dialog-actions`, `.error`. Test hooks are `data-testid` attributes, those may change, the selectors above are meant to stay.


## Window title bar
The desktop window has no operating system title bar. `#titlebar` (logo, title, minimise, maximise, close) replaces it and is the drag area (`--wails-draggable: drag`). It is hidden in web mode. Themes can style `#titlebar` and set `--titlebar-height`.

## Accessibility and motion
- Every built-in theme must pass `TestBuiltInThemesMeetWCAGContrast`: text 4.5:1 on its backgrounds (window, panels, rows, menus, buttons, tabs), header text on header, accent text on accent, status colors on panels, and 3:1 for the accent, strong borders, icons and focus ring. Define these variables as `#rrggbb` so the test can read them. Add `--color-progress-text` for the percentage inside progress bars, and `--color-focus` for the keyboard focus ring.
- Controls show a visible `:focus-visible` outline; themes that cut corners with `clip-path` keep the outline inside (`outline-offset: -3px`).
- Animations only use `transform` and `opacity` (cheap, no layout) and are turned off by `prefers-reduced-motion: reduce`. Table rows re-render often, so theme animations live on titlebar, tabs, menus, dialogs and panels, not on rows.
- Netwatch: monospace, bracketed controls, CRT scanlines with a slow scan bar, blinking cursor in the title, stepped boot-in of panels. Arasaka: wide condensed uppercase, cut corners, hazard stripe and a light sweep in the title bar, slide-in panels, hover fill on buttons.

## Glass
The main window is created translucent (`BackgroundTypeTranslucent` with an alpha 0 colour; Acrylic backdrop on Windows 11, frosted backdrop on macOS). Every other theme paints an opaque page, so nothing changes for them. The Glass theme leaves `html` and `body` transparent and draws its panels with `rgba` fills (72 to 86 percent dark blue) plus `backdrop-filter: blur`, so the desktop shows through the window. On Windows and macOS the system blurs what is behind the window. On Linux the wallpaper shows through as the compositor gives it: the window is not blurred unless your compositor blurs transparent windows (for example the KDE Blur effect or a Hyprland blur rule). Without a compositor the window is black. In web mode the page is transparent over the browser tab. Contrast is checked on the opaque colours of the theme; text stays readable over a white wallpaper because the panel fills are at least 72 percent opaque.

## Glass and the window
Glass is a frosted-glass design: a bright colour wallpaper is painted by the page itself, the panels, menus and dialogs are translucent white-tinted layers with a 28 px blur and saturation boost over it, light edges, soft shadows and pill shaped buttons. It does not depend on what is behind the window, so it looks the same on every desktop. The window is created transparent on Linux (the program adds one GTK CSS rule for `window.background`) so that the rounded corners of the page show through; a compositor is needed for the corners (KDE Plasma, GNOME and most Wayland desktops have one), without one they show black.

## Fonts and the modern base
The interface font is Inter (variable, bundled, with its Latin, Latin Extended and Cyrillic subsets) so text looks the same and smooth on every system; Netwatch uses JetBrains Mono, Arasaka Oxanium, Cyberpunk Rajdhani and ctOS Barlow Condensed, all bundled (`app/frontend/fonts`, SIL OFL). `style.css` carries the shared modern touches that every theme inherits and may override: focus rings, soft radii, tabular numbers, quiet table headers, slim scrollbars. Dark and Classic Light follow the Tailwind slate and blue palettes; the other themes keep their own colours and shapes. `TestEveryThemeKeepsTextReadableInEveryState` and the WCAG test keep every theme readable.

Netwatch changes screens with a slow left to right scanline reveal (a soft mask edge for panels and dialogs, a wipe for menus) instead of flashing, and none of its animations blink faster than once a second. All of them stop with the system setting "reduce motion". In Glass the bars are the most opaque layer and the lists are the most transparent, so the desktop shows through behind the entries while the text stays readable.
