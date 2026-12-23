import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { Announcement_AnnouncementThemeSchema } from "@/types/proto-es/v1/setting_service_pb";
import { hexToColor } from "@/utils/css";
import {
  ANNOUNCEMENT_PRESETS,
  matchPresetKey,
  resolveAnnouncementTheme,
} from "./announcement-theme";

describe("announcement presets", () => {
  test.each([
    ["info", "#4f46e5", "#2b66ff"],
    ["warning", "#f59e0b", "#95450f"],
    ["critical", "#dc2626", "#b8261e"],
  ] as const)(
    "recognizes saved %s colors without replacing them",
    (key, previous, current) => {
      expect(ANNOUNCEMENT_PRESETS[key]).toEqual({
        background: current,
        text: "#ffffff",
      });

      for (const background of [previous, current]) {
        const saved = resolveAnnouncementTheme({
          theme: create(Announcement_AnnouncementThemeSchema, {
            background: hexToColor(background),
            text: hexToColor("#ffffff"),
          }),
        });
        expect(saved).toEqual({ background, text: "#ffffff" });
        expect(matchPresetKey(saved)).toBe(key);
        expect(matchPresetKey({ ...saved, text: "#000000" })).toBe("custom");
      }
    }
  );
});
