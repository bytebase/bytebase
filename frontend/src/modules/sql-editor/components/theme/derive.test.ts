// @vitest-environment node
import { describe, expect, test } from "vitest";
import {
  deriveThemeFromAnchors,
  isDarkTheme,
  monacoThemeName,
  resolveAdminTheme,
  type ThemeAnchors,
  themeToAnchors,
  themeToCssVars,
  validateTheme,
} from "./derive";
import { PRESET_BY_ID } from "./presets";
import {
  DEFAULT_DARK_EDITOR_THEME,
  DEFAULT_LIGHT_EDITOR_THEME,
  SQL_EDITOR_THEME_TOKENS,
  type SQLEditorTheme,
} from "./types";

// Minimal complete fixture (token values arbitrary but every key present).
const fixture = (over: Partial<SQLEditorTheme> = {}): SQLEditorTheme => {
  const tokens = Object.fromEntries(
    SQL_EDITOR_THEME_TOKENS.map((k) => [k, "#010203"])
  ) as SQLEditorTheme["tokens"];
  return {
    id: "fixture",
    name: "Fixture",
    monacoBase: "vs",
    tokens,
    ...over,
  };
};

describe("themeToCssVars", () => {
  test("maps every chrome token to a --color-* CSS property", () => {
    const { tokens } = fixture();
    tokens["--color-main-text"] = "#ffffff";
    tokens["--color-accent-text"] = "#ffffff";
    tokens["--color-control-light"] = "#ffffff";
    tokens["--color-control-placeholder"] = "#ffffff";
    const vars = themeToCssVars(tokens);
    for (const token of SQL_EDITOR_THEME_TOKENS) {
      expect(vars[token]).toBe(
        tokens[token] === "#ffffff" ? "255 255 255" : "1 2 3"
      );
    }
  });
  test("matches the workspace Night actions and soft states in a default light scope", () => {
    const vars = themeToCssVars({ ...PRESET_BY_ID.light.tokens });
    expect(vars).toMatchObject({
      "--color-main": "11 17 15",
      "--color-primary": "11 17 15",
      "--color-primary-hover": "45 53 53",
      "--color-primary-pressed": "45 53 53",
      "--color-primary-text": "255 255 255",
      "--color-primary-hover-text": "255 255 255",
      "--color-primary-pressed-text": "255 255 255",
      "--color-primary-disabled": "244 245 246",
      "--color-primary-disabled-text": "139 148 155",
      "--color-choice": "11 17 15",
      "--color-choice-text": "255 255 255",
      "--color-choice-bg": "238 240 242",
      "--color-choice-hover": "228 231 234",
      "--color-choice-bg-text": "11 17 15",
      "--color-selected": "233 238 249",
      "--color-selected-hover": "219 230 250",
      "--color-selected-text": "28 73 190",
      "--color-accent": "43 102 255",
      "--color-indicator": "43 102 255",
      "--color-control-outline": "117 127 140",
      "--color-link": "28 73 190",
    });
  });
  test("keeps the stronger custom light accent for links without changing saved tokens", () => {
    const { tokens } = deriveThemeFromAnchors(lightAnchors, "Custom");
    const vars = themeToCssVars(tokens);
    expect(vars["--color-link"]).toBe("79 70 229");
    expect(vars["--color-accent-hover"]).toBe("114 107 234");
    expect(vars["--color-accent-text"]).toBe("255 255 255");
    expect(vars["--color-accent-hover-text"]).toBe("0 0 0");
    expect(vars["--color-primary"]).toBe("24 24 27");
    expect(vars["--color-selected"]).toBe("234 233 252");
    expect(vars["--color-selected-hover"]).toBe("220 218 250");
    expect(vars["--color-selected-text"]).toBe("79 70 229");
    expect(tokens).not.toHaveProperty("--color-primary");
    expect(tokens).not.toHaveProperty("--color-selected");
    expect(tokens).not.toHaveProperty("--color-link");
  });
  test.each([
    { id: "dark", link: "192 198 252" },
    { id: "solarized-dark", link: "113 181 229" },
  ])("keeps links and filled controls readable in $id", ({ id, link }) => {
    const vars = themeToCssVars(PRESET_BY_ID[id].tokens);
    expect(vars["--color-link"]).toBe(link);
    expect(vars["--color-accent-text"]).toBe("0 0 0");
    expect(vars["--color-accent-hover-text"]).toBe("0 0 0");
  });
  test.each([
    {
      id: "dark",
      selected: "38 39 55",
      hover: "44 44 72",
      text: "129 140 248",
    },
    {
      id: "solarized-dark",
      selected: "5 55 73",
      hover: "8 62 85",
      text: "95 172 225",
    },
  ])(
    "uses light primary actions and subdued selections in $id",
    ({ id, selected, hover, text }) => {
      const vars = themeToCssVars(PRESET_BY_ID[id].tokens);
      expect(vars["--color-primary"]).toBe(vars["--color-main"]);
      expect(vars["--color-primary-text"]).toBe(vars["--color-main-text"]);
      expect(vars["--color-primary-hover"]).toBe(vars["--color-main-hover"]);
      expect(vars["--color-primary-pressed-text"]).toBe(
        vars["--color-main-text"]
      );
      expect(vars["--color-primary-disabled"]).toBe(vars["--color-control-bg"]);
      expect(vars["--color-selected"]).toBe(selected);
      expect(vars["--color-selected-hover"]).toBe(hover);
      expect(vars["--color-selected-text"]).toBe(text);
    }
  );
  test("keeps custom dark selections readable on hover without mutating the saved accent", () => {
    const { tokens } = deriveThemeFromAnchors(darkAnchors, "Custom");
    const vars = themeToCssVars(tokens);
    expect(vars["--color-selected-text"]).toBe("148 149 245");
    expect(vars["--color-accent-hover"]).toBe("121 123 242");
    expect(tokens["--color-accent"]).toBe(darkAnchors.accent);
  });
  test("lightens the stronger link color when selected hover reduces its contrast", () => {
    const vars = themeToCssVars({
      ...PRESET_BY_ID.dark.tokens,
      "--color-background": "#101010",
      "--color-control-bg": "#101010",
      "--color-control-bg-hover": "#101010",
      "--color-accent": "#ff0000",
      "--color-accent-hover": "#707070",
    });
    expect(vars["--color-link"]).toBe("255 51 51");
    expect(vars["--color-accent"]).toBe("255 0 0");
  });
  test("keeps primary labels readable when a saved theme has a saturated main color", () => {
    const tokens = {
      ...PRESET_BY_ID.dark.tokens,
      "--color-main": "#00aa00",
      "--color-main-hover": "#008800",
      "--color-main-text": "#ffffff",
    };
    const vars = themeToCssVars(tokens);
    expect(vars["--color-primary-text"]).toBe("0 0 0");
    expect(vars["--color-primary-hover-text"]).toBe("255 255 255");
    expect(vars["--color-primary-pressed-text"]).toBe("0 0 0");
    expect(tokens["--color-main-text"]).toBe("#ffffff");
  });
  test.each([
    { id: "light", rest: "255 255 255", hover: "255 255 255" },
    { id: "dark", rest: "0 0 0", hover: "0 0 0" },
    { id: "solarized-dark", rest: "255 255 255", hover: "0 0 0" },
  ])(
    "chooses destructive label contrast independently per state in $id",
    ({ id, rest, hover }) => {
      const { tokens } = PRESET_BY_ID[id];
      const vars = themeToCssVars(tokens);
      expect(vars["--color-error-text"]).toBe(rest);
      expect(vars["--color-error-hover-text"]).toBe(hover);
      expect(tokens).not.toHaveProperty("--color-error-text");
      expect(tokens).not.toHaveProperty("--color-error-hover-text");
    }
  );
  test("normalizes the legacy warning foreground in saved dark token snapshots", () => {
    const tokens = {
      ...PRESET_BY_ID.dark.tokens,
      "--color-warning": "#f59e0b",
      "--color-warning-hover": "#b45309",
      "--color-error-hover": "#b91c1c",
      "--color-success-hover": "#15803d",
    };
    const savedTokens = { ...tokens };

    const vars = themeToCssVars(tokens);

    expect(vars["--color-warning-hover"]).toBe("253 224 71");
    expect(vars["--color-warning"]).toBe("245 158 11");
    expect(vars["--color-error-hover"]).toBe("185 28 28");
    expect(vars["--color-success-hover"]).toBe("21 128 61");
    expect(tokens).toEqual(savedTokens);
  });
  test.each([
    { id: "light", warningHover: "122 56 12" },
    { id: "dark", warningHover: "253 224 71" },
    { id: "solarized-dark", warningHover: "204 153 0" },
  ])("preserves the $id preset warning foreground", ({ id, warningHover }) => {
    expect(
      themeToCssVars(PRESET_BY_ID[id].tokens)["--color-warning-hover"]
    ).toBe(warningHover);
  });
  test.each([
    {
      warning: "#f59e0b",
      warningHover: "#cc9900",
      expected: "204 153 0",
    },
    {
      warning: "#b58900",
      warningHover: "#b45309",
      expected: "180 83 9",
    },
  ])(
    "preserves a custom dark warning pair $warning / $warningHover",
    ({ warning, warningHover, expected }) => {
      const tokens = {
        ...deriveThemeFromAnchors(darkAnchors, "Custom").tokens,
        "--color-warning": warning,
        "--color-warning-hover": warningHover,
      };
      expect(themeToCssVars(tokens)["--color-warning-hover"]).toBe(expected);
    }
  );
});

describe("monacoThemeName", () => {
  test("returns the theme's registered editor theme id (monacoBase)", () => {
    expect(monacoThemeName(fixture({ monacoBase: "Dark Modern" }))).toBe(
      "Dark Modern"
    );
  });
});

// Helpers that set a recognizably light/dark chrome background, since
// `isDarkTheme` (and thus resolveAdminTheme/themeColorScheme) keys off it.
const lightThemed = (over: Partial<SQLEditorTheme> = {}) =>
  fixture({
    ...over,
    tokens: {
      ...fixture().tokens,
      "--color-background": "#ffffff",
    } as SQLEditorTheme["tokens"],
  });
const darkThemed = (over: Partial<SQLEditorTheme> = {}) =>
  fixture({
    ...over,
    tokens: {
      ...fixture().tokens,
      "--color-background": "#1e1e1e",
    } as SQLEditorTheme["tokens"],
  });

describe("isDarkTheme", () => {
  test("preserves theme mode for midtones independently of text contrast", () => {
    const theme = fixture();
    theme.tokens["--color-background"] = "#999999";
    expect(isDarkTheme(theme)).toBe(false);
  });
  test("keys off the chrome background luminance, not monacoBase", () => {
    // A light theme that nonetheless carries a dark editor theme id.
    expect(isDarkTheme(lightThemed({ monacoBase: "Dark Modern" }))).toBe(false);
    expect(isDarkTheme(darkThemed({ monacoBase: "vs" }))).toBe(true);
  });
});

describe("resolveAdminTheme", () => {
  test("keeps a dark selected theme", () => {
    expect(resolveAdminTheme(darkThemed({ id: "monokai" })).id).toBe("monokai");
  });
  test("falls back to the dark preset for a light selected theme", () => {
    expect(resolveAdminTheme(lightThemed({ id: "light" })).id).toBe("dark");
  });
});

describe("validateTheme", () => {
  test("passes a complete theme", () => {
    expect(() => validateTheme(fixture())).not.toThrow();
  });
  test("throws when a chrome token is missing", () => {
    const bad = fixture();
    // @ts-expect-error intentionally drop a token
    delete bad.tokens["--color-accent"];
    expect(() => validateTheme(bad)).toThrow(/--color-accent/);
  });
  test("throws when a chrome token is not a hex color", () => {
    const bad = fixture({
      tokens: {
        ...fixture().tokens,
        "--color-accent": "1 2 3",
      } as SQLEditorTheme["tokens"],
    });
    expect(() => validateTheme(bad)).toThrow(/--color-accent/);
  });
});

const lightAnchors: ThemeAnchors = {
  background: "#ffffff",
  text: "#18181b",
  accent: "#4f46e5",
  border: "#e5e7eb",
};
const darkAnchors: ThemeAnchors = {
  background: "#1e1e1e",
  text: "#f4f4f5",
  accent: "#6366f1",
  border: "#3f3f46",
};

describe("editor control contrast", () => {
  test.each([
    PRESET_BY_ID.light,
    PRESET_BY_ID.dark,
    PRESET_BY_ID["solarized-dark"],
    deriveThemeFromAnchors(lightAnchors, "Custom light"),
    deriveThemeFromAnchors(darkAnchors, "Custom dark"),
    deriveThemeFromAnchors(
      { ...lightAnchors, accent: "#fefefe" },
      "Faint accent"
    ),
  ])(
    "keeps indicators, links, secondary labels and placeholders readable in $name",
    ({ tokens }) => {
      const saved = { ...tokens };
      const vars = themeToCssVars(tokens);
      const luminance = (key: string) => {
        const [r, g, b] = vars[`--color-${key}`].split(" ").map((value) => {
          const v = Number(value) / 255;
          return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
        });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };
      const check = (fg: string, bg: string, minimum: number) => {
        const a = luminance(fg);
        const b = luminance(bg);
        expect(
          (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05),
          `${fg} on ${bg}`
        ).toBeGreaterThanOrEqual(minimum);
      };
      for (const bg of [
        "background",
        "control-bg",
        "control-bg-hover",
        "selected",
        "selected-hover",
        "choice-bg",
        "choice-hover",
      ]) {
        check("control-outline", bg, 3);
        check("choice", bg, 3);
        check("indicator", bg, 3);
        check("link", bg, 4.5);
        check("control-light", bg, 4.5);
        check("control-placeholder", bg, 4.5);
      }
      check("indicator-text", "indicator", 4.5);
      check("choice-text", "choice", 4.5);
      check("choice-bg-text", "choice-bg", 4.5);
      check("choice-bg-text", "choice-hover", 4.5);
      expect(vars["--color-choice-bg"]).not.toBe(vars["--color-choice-hover"]);
      expect(vars["--color-choice-bg"]).not.toBe(vars["--color-background"]);
      check("selected-text", "selected", 4.5);
      check("selected-text", "selected-hover", 4.5);
      expect(tokens).toEqual(saved);
    }
  );
});

describe("deriveThemeFromAnchors", () => {
  test("complete + valid", () => {
    const t = deriveThemeFromAnchors(lightAnchors, "Brand");
    expect(() => validateTheme(t)).not.toThrow();
    expect(Object.keys(t.tokens)).toHaveLength(SQL_EDITOR_THEME_TOKENS.length);
    expect(t.name).toBe("Brand");
  });
  test("anchors map to direct tokens", () => {
    const t = deriveThemeFromAnchors(lightAnchors, "B");
    expect(t.tokens["--color-background"]).toBe("#ffffff");
    expect(t.tokens["--color-main"]).toBe("#18181b");
    expect(t.tokens["--color-accent"]).toBe("#4f46e5");
    expect(t.tokens["--color-block-border"]).toBe("#e5e7eb");
  });
  test("surface is derived from the background (not an anchor)", () => {
    // white bg nudged 6% toward near-black text → a light gray.
    expect(
      deriveThemeFromAnchors(lightAnchors, "B").tokens["--color-control-bg"]
    ).toBe("#f1f1f1");
  });
  test("monacoBase default by luminance", () => {
    expect(deriveThemeFromAnchors(lightAnchors, "L").monacoBase).toBe(
      DEFAULT_LIGHT_EDITOR_THEME
    );
    expect(deriveThemeFromAnchors(darkAnchors, "D").monacoBase).toBe(
      DEFAULT_DARK_EDITOR_THEME
    );
  });
  test("explicit monacoBase overrides luminance", () => {
    // Light anchors derive `vs`, but an explicit base wins (and vice versa).
    expect(
      deriveThemeFromAnchors(lightAnchors, "L", "vs-dark").monacoBase
    ).toBe("vs-dark");
    expect(deriveThemeFromAnchors(darkAnchors, "D", "vs").monacoBase).toBe(
      "vs"
    );
  });
  test.each([
    { anchors: lightAnchors, preset: "light" },
    { anchors: darkAnchors, preset: "dark" },
  ])(
    "uses the $preset semantic palette for $anchors.background",
    ({ anchors, preset }) => {
      const { tokens } = deriveThemeFromAnchors(anchors, "Brand");
      for (const key of [
        "--color-warning",
        "--color-warning-hover",
        "--color-error",
        "--color-error-hover",
        "--color-success",
        "--color-success-hover",
        "--color-matrix-green",
        "--color-matrix-green-hover",
      ] as const) {
        expect(tokens[key]).toBe(PRESET_BY_ID[preset].tokens[key]);
      }
    }
  );
  test("info mirrors the accent (not a fixed status color)", () => {
    const t = deriveThemeFromAnchors(lightAnchors, "A").tokens;
    expect(t["--color-info"]).toBe(t["--color-accent"]);
    expect(t["--color-info-hover"]).toBe(t["--color-accent-hover"]);
  });
});

describe("themeToAnchors", () => {
  test("round-trips", () => {
    expect(themeToAnchors(deriveThemeFromAnchors(darkAnchors, "D"))).toEqual(
      darkAnchors
    );
  });
});
