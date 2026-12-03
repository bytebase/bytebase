import { vi } from "vitest";

// util.ts transitively pulls in i18n-aware modules; stub the i18n surface so
// importing the highlight helper doesn't require the full i18n runtime.
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));
