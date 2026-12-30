import type { CSSProperties } from "react";
import {
  contrastRatio,
  hexToRgb,
  MIN_TEXT_CONTRAST,
  onFill,
  type RGB3,
  relativeLuminance,
} from "@/lib/color-contrast";
// Import base presets directly: the barrel can include presets derived here.
import { dark } from "./presets/dark";
import { light } from "./presets/light";
import {
  DEFAULT_DARK_EDITOR_THEME,
  DEFAULT_LIGHT_EDITOR_THEME,
  SQL_EDITOR_THEME_TOKENS,
  type SQLEditorTheme,
} from "./types";

/** Chrome: tokens → inline CSS custom properties for a container's `style`. */
export function themeToCssVars(
  tokens: SQLEditorTheme["tokens"]
): CSSProperties & Record<string, string> {
  const vars: Record<string, string> = {};
  for (const token of SQL_EDITOR_THEME_TOKENS) {
    vars[token] = hexToRgbString(tokens[token]);
  }
  // Adjust contrast per scope without changing the saved theme.
  Object.assign(vars, surfaceColors(tokens));
  vars["--color-accent-text"] = onFill(
    tokens["--color-accent"],
    tokens["--color-accent-text"]
  );
  vars["--color-accent-hover-text"] = onFill(
    tokens["--color-accent-hover"],
    tokens["--color-accent-text"]
  );
  vars["--color-error-text"] = onFill(tokens["--color-error"]);
  vars["--color-error-hover-text"] = onFill(tokens["--color-error-hover"]);

  // Saved custom themes contain full token snapshots; normalize only the legacy warning pair.
  if (
    luminance(hexToRgb(tokens["--color-background"])) < 0.5 &&
    tokens["--color-warning"] === "#f59e0b" &&
    tokens["--color-warning-hover"] === "#b45309"
  ) {
    vars["--color-warning-hover"] = hexToRgbString(
      dark.tokens["--color-warning-hover"]
    );
  }
  return vars as CSSProperties & Record<string, string>;
}

/**
 * The registered Monaco/VSCode theme id to apply via `monaco.editor.setTheme`
 * for this theme — i.e. its `monacoBase` (e.g. "vs-dark", "Dark Modern"). Kept
 * as a function so call sites read intent ("the editor theme to apply") rather
 * than poking the field.
 */
export function monacoThemeName(theme: SQLEditorTheme): string {
  return theme.monacoBase;
}

/** Whether the theme reads as dark (by its chrome background luminance). */
export function isDarkTheme(theme: SQLEditorTheme): boolean {
  return luminance(hexToRgb(theme.tokens["--color-background"])) < 0.5;
}

/**
 * Admin foreground resolution: keep a dark theme, else fall back to the dark
 * preset (admin mode is always dark).
 */
export function resolveAdminTheme(selected: SQLEditorTheme): SQLEditorTheme {
  return isDarkTheme(selected) ? selected : dark;
}

/**
 * The CSS `color-scheme` for a theme. Apply it (`style.colorScheme`) alongside
 * the token vars so the platform renders NATIVE controls — date pickers,
 * scrollbars, `<select>` popups — to match. These are drawn by the browser/OS
 * and can't be styled with our `--color-*` tokens; `color-scheme` is the only
 * lever. Keyed off the Monaco base so a dark theme reports `dark`.
 */
export function themeColorScheme(theme: SQLEditorTheme): "dark" | "light" {
  return isDarkTheme(theme) ? "dark" : "light";
}

/** Throws if any chrome token is missing. */
export function validateTheme(theme: SQLEditorTheme): void {
  for (const token of SQL_EDITOR_THEME_TOKENS) {
    const value = theme.tokens[token];
    if (typeof value !== "string" || !isHexColor(value)) {
      throw new TypeError(`theme "${theme.id}" missing chrome token ${token}`);
    }
  }
}

/**
 * The 4 colors an admin picks (each a `#rrggbb` hex). We derive all 29 chrome
 * tokens from these — the elevated "surface" is the background nudged toward the
 * text, status + matrix-green retain their semantic colors.
 */
export interface ThemeAnchors {
  background: string;
  text: string;
  accent: string;
  border: string;
}

const isHexColor = (value: string): boolean => /^#[\da-fA-F]{6}$/.test(value);
const normalizeRgb = (c: RGB3): RGB3 =>
  c.map((n) => Math.max(0, Math.min(255, Math.round(n)))) as RGB3;
const toHex = (c: RGB3): string =>
  "#" +
  normalizeRgb(c)
    .map((n) => n.toString(16).padStart(2, "0"))
    .join("");
const hexToRgbString = (h: string): string =>
  normalizeRgb(hexToRgb(h)).join(" ");
const mix = (a: RGB3, b: RGB3, t: number): RGB3 =>
  a.map((v, i) => v + (b[i] - v) * t) as RGB3;
const luminance = ([r, g, b]: RGB3): number =>
  (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;

function surfaceColors(tokens: SQLEditorTheme["tokens"]) {
  // Nested light scopes must reset the parent theme, even for a copied preset.
  const defaultLight = SQL_EDITOR_THEME_TOKENS.every(
    (key) => tokens[key] === light.tokens[key]
  );
  const primary = tokens["--color-main"];
  const hover = tokens["--color-main-hover"];
  const pressed = defaultLight
    ? hover
    : toHex(mix(hexToRgb(primary), hexToRgb(hover), 0.5));
  const disabled = defaultLight ? "#f4f5f6" : tokens["--color-control-bg"];
  const background = hexToRgb(tokens["--color-background"]);
  const accent = hexToRgb(tokens["--color-accent"]);
  const selected = defaultLight
    ? "#e9eef9"
    : toHex(mix(background, accent, 0.12));
  const selectedHover = defaultLight
    ? "#dbe6fa"
    : toHex(mix(background, accent, 0.2));
  const label = tokens["--color-main-text"];
  const surfaces = [
    tokens["--color-background"],
    tokens["--color-control-bg"],
    tokens["--color-control-bg-hover"],
    selected,
    selectedHover,
  ];
  // Keep neutral tints inside the existing contrast range so a saved theme's
  // links and focus rings do not change elsewhere in the editor.
  const darkSurface = luminance(background) < 0.5;
  const limit = (darkSurface ? Math.max : Math.min)(
    ...surfaces.map(relativeLuminance)
  );
  const choice = contrastShade([primary], surfaces, 3);
  const tint = (percent: number) =>
    toHex(mix(background, hexToRgb(choice), percent / 100));
  let strength = darkSurface ? 15 : 10;
  while (strength > 0) {
    const value = relativeLuminance(tint(strength));
    if (darkSurface ? value <= limit : value >= limit) break;
    strength--;
  }
  const choiceBg = defaultLight
    ? "#eef0f2"
    : tint(strength * (darkSurface ? 2 / 3 : 0.6));
  const choiceHover = defaultLight ? "#e4e7ea" : tint(strength);
  const indicator = contrastShade([tokens["--color-accent"]], surfaces, 3);
  const outline = contrastShade(
    [defaultLight ? "#757f8c" : tokens["--color-control-border"]],
    surfaces,
    3
  );
  const accents = [tokens["--color-accent"], tokens["--color-accent-hover"]];
  return {
    "--color-control-light": hexToRgbString(
      contrastShade([tokens["--color-control-light"]], surfaces)
    ),
    "--color-control-placeholder": hexToRgbString(
      contrastShade([tokens["--color-control-placeholder"]], surfaces)
    ),
    "--color-control-outline": hexToRgbString(outline),
    "--color-indicator": hexToRgbString(indicator),
    "--color-indicator-text": onFill(indicator, tokens["--color-accent-text"]),
    "--color-choice": hexToRgbString(choice),
    "--color-choice-text": onFill(choice, label),
    "--color-choice-bg": hexToRgbString(choiceBg),
    "--color-choice-hover": hexToRgbString(choiceHover),
    "--color-choice-bg-text": hexToRgbString(
      contrastShade([tokens["--color-main"]], [choiceBg, choiceHover])
    ),
    "--color-link": hexToRgbString(contrastShade(accents, surfaces)),
    "--color-primary": hexToRgbString(primary),
    "--color-primary-text": onFill(primary, label),
    "--color-primary-hover": hexToRgbString(hover),
    "--color-primary-hover-text": onFill(hover, label),
    "--color-primary-pressed": hexToRgbString(pressed),
    "--color-primary-pressed-text": onFill(pressed, label),
    "--color-primary-disabled": hexToRgbString(disabled),
    "--color-primary-disabled-text": defaultLight
      ? "139 148 155"
      : onFill(disabled, tokens["--color-control-light"]),
    "--color-selected": hexToRgbString(selected),
    "--color-selected-hover": hexToRgbString(selectedHover),
    "--color-selected-text": hexToRgbString(
      contrastShade(accents, [selected, selectedHover])
    ),
  };
}

function contrastShade(
  candidates: string[],
  backgrounds: string[],
  minimum = MIN_TEXT_CONTRAST
): string {
  const surfaces = backgrounds.map(relativeLuminance);
  const contrast = (color: string) => {
    const fg = relativeLuminance(color);
    return Math.min(...surfaces.map((bg) => contrastRatio(fg, bg)));
  };
  const color = candidates.reduce((best, next) =>
    contrast(best) >= contrast(next) ? best : next
  );
  if (contrast(color) >= minimum) return color;

  // A readable accent on the canvas can still disappear on a selected row.
  const target =
    contrast("#ffffff") > contrast("#000000") ? "#ffffff" : "#000000";
  const from = hexToRgb(color);
  const to = hexToRgb(target);
  for (let step = 1; step <= 10; step++) {
    const shade = toHex(mix(from, to, step / 10));
    if (contrast(shade) >= minimum) return shade;
  }
  return contrast(target) > contrast(color) ? target : color;
}

/**
 * Derive a complete theme from 4 anchors: background, main text, accent, and
 * block border. Other chrome tokens are blended to keep contrast; status and
 * matrix colors stay semantic.
 * `monacoBase` defaults to the background luminance (dark background →
 * `vs-dark`), but callers may pass an explicit base to override that — the
 * editor's syntax palette (light/dark) is then admin-chosen, not inferred.
 */
export function deriveThemeFromAnchors(
  anchors: ThemeAnchors,
  name: string,
  monacoBase?: SQLEditorTheme["monacoBase"]
): SQLEditorTheme {
  const bg = hexToRgb(anchors.background);
  const text = hexToRgb(anchors.text);
  const accent = hexToRgb(anchors.accent);
  const border = hexToRgb(anchors.border);
  const isDark = luminance(bg) < 0.5;
  const elevate = (c: RGB3, t: number) => mix(c, text, t); // toward text (more contrast)
  const recede = (c: RGB3, t: number) => mix(c, bg, t); // toward background

  // Elevated surface (panels/headers/hover) — the background nudged toward the
  // text. Derived (not an anchor) so the admin only picks 4 colors.
  const surface = elevate(bg, 0.06);
  const accentHex = toHex(accent);
  const accentHover = toHex(
    isDark ? elevate(accent, 0.15) : recede(accent, 0.2)
  );

  const tokens: SQLEditorTheme["tokens"] = {
    ...(isDark ? dark : light).tokens,
    "--color-background": toHex(bg),
    "--color-dark-bg": toHex(bg),
    "--color-control-bg": toHex(surface),
    "--color-control-bg-hover": toHex(elevate(surface, 0.06)),
    "--color-control": toHex(text),
    "--color-control-hover": toHex(recede(text, 0.15)),
    "--color-control-light": toHex(recede(text, 0.3)),
    "--color-control-light-hover": toHex(recede(text, 0.15)),
    "--color-control-placeholder": toHex(recede(text, 0.5)),
    "--color-control-border": toHex(border),
    "--color-block-border": toHex(border),
    "--color-link-hover": toHex(border),
    "--color-accent": accentHex,
    "--color-accent-hover": accentHover,
    "--color-accent-disabled": toHex(recede(accent, 0.5)),
    // Use the more contrasting anchor for labels on filled selections.
    "--color-accent-text":
      Math.abs(luminance(bg) - luminance(accent)) >=
      Math.abs(luminance(text) - luminance(accent))
        ? toHex(bg)
        : toHex(text),
    // Info mirrors the brand accent (warning/error/success stay semantic).
    "--color-info": accentHex,
    "--color-info-hover": accentHover,
    "--color-main": toHex(text),
    "--color-main-hover": toHex(recede(text, 0.2)),
    "--color-main-text": luminance(text) < 0.5 ? "#ffffff" : "#18181b",
  };

  const theme: SQLEditorTheme = {
    id: "",
    name,
    monacoBase:
      monacoBase ??
      (isDark ? DEFAULT_DARK_EDITOR_THEME : DEFAULT_LIGHT_EDITOR_THEME),
    tokens,
  };
  validateTheme(theme); // throws if a key is missing
  return theme;
}

/** Inverse of {@link deriveThemeFromAnchors}: recover the 4 picked anchors. */
export function themeToAnchors(theme: SQLEditorTheme): ThemeAnchors {
  return {
    background: theme.tokens["--color-background"],
    text: theme.tokens["--color-main"],
    accent: theme.tokens["--color-accent"],
    border: theme.tokens["--color-block-border"],
  };
}
