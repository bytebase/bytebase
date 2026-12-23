import type { Announcement } from "@/types/proto-es/v1/setting_service_pb";
import { colorToHex } from "@/utils/css";

export interface AnnouncementTheme {
  background: string;
  text: string;
}

export type AnnouncementPresetKey = "info" | "warning" | "critical";

/**
 * Built-in presets are a frontend-only concept that seed the two banner colors.
 * Each value is a #rrggbb hex color. The normal background matches
 * `--color-accent`; warning and critical match their semantic tokens.
 */
export const ANNOUNCEMENT_PRESETS: Record<
  AnnouncementPresetKey,
  AnnouncementTheme
> = {
  info: { background: "#2b66ff", text: "#ffffff" },
  warning: { background: "#95450f", text: "#ffffff" },
  critical: { background: "#b8261e", text: "#ffffff" },
};

// Saved announcements store colors, not preset keys. Recognize earlier presets
// in the selector without changing their stored colors or preview.
const LEGACY_PRESET_BACKGROUNDS: Record<AnnouncementPresetKey, string> = {
  info: "#4f46e5",
  warning: "#f59e0b",
  critical: "#dc2626",
};

export const ANNOUNCEMENT_PRESET_KEYS: AnnouncementPresetKey[] = [
  "info",
  "warning",
  "critical",
];

/**
 * Resolves the banner theme for an announcement.
 *
 * Prefers the stored `theme`, defaulting to the `info` preset.
 */
export function resolveAnnouncementTheme(
  announcement: Pick<Announcement, "theme"> | undefined
): AnnouncementTheme {
  if (announcement?.theme?.background) {
    return {
      background: colorToHex(announcement.theme.background),
      text: announcement.theme.text
        ? colorToHex(announcement.theme.text)
        : ANNOUNCEMENT_PRESETS.info.text,
    };
  }
  return ANNOUNCEMENT_PRESETS.info;
}

export function matchPresetKey(
  theme: AnnouncementTheme
): AnnouncementPresetKey | "custom" {
  for (const key of ANNOUNCEMENT_PRESET_KEYS) {
    const preset = ANNOUNCEMENT_PRESETS[key];
    if (
      theme.text === preset.text &&
      (theme.background === preset.background ||
        theme.background === LEGACY_PRESET_BACKGROUNDS[key])
    ) {
      return key;
    }
  }
  return "custom";
}
