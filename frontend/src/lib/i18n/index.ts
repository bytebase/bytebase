import i18next from "i18next";
import { initReactI18next } from "react-i18next";
import arSADynamic from "@/locales/dynamic/ar-SA.json";
import enUSDynamic from "@/locales/dynamic/en-US.json";
import esESDynamic from "@/locales/dynamic/es-ES.json";
import jaJPDynamic from "@/locales/dynamic/ja-JP.json";
import viVNDynamic from "@/locales/dynamic/vi-VN.json";
import zhCNDynamic from "@/locales/dynamic/zh-CN.json";
import arSA from "@/locales/ar-SA.json";
import enUS from "@/locales/en-US.json";
import esES from "@/locales/es-ES.json";
import jaJP from "@/locales/ja-JP.json";
import arSASQLReview from "@/locales/sql-review/ar-SA.json";
import enUSSQLReview from "@/locales/sql-review/en-US.json";
import esESSQLReview from "@/locales/sql-review/es-ES.json";
import jaJPSQLReview from "@/locales/sql-review/ja-JP.json";
import viVNSQLReview from "@/locales/sql-review/vi-VN.json";
import zhCNSQLReview from "@/locales/sql-review/zh-CN.json";
import viVN from "@/locales/vi-VN.json";
import zhCN from "@/locales/zh-CN.json";

const STORAGE_KEY_LANGUAGE = "bb.language";

function getLocale(): string {
  // Runs at module scope through i18n.init below, so it must not assume a DOM:
  // any test that transitively imports this module would otherwise need jsdom.
  if (typeof localStorage === "undefined") {
    return "en-US";
  }
  const stored = localStorage.getItem(STORAGE_KEY_LANGUAGE) ?? "";
  if (stored) {
    try {
      const parsed = JSON.parse(stored);
      if (typeof parsed === "string" && parsed) return parsed;
    } catch {
      if (stored) return stored;
    }
  }
  const nav = navigator.language;
  // Regional Arabic (ar-EG, ar-AE, ...) uses the one Arabic bundle.
  if (nav.split("-")[0] === "ar") return "ar-SA";
  const mapping: Record<string, string> = {
    en: "en-US",
    ja: "ja-JP",
    es: "es-ES",
    vi: "vi-VN",
    ar: "ar-SA",
  };
  return mapping[nav] ?? (nav.includes("-") ? nav : "en-US");
}

function buildTranslation({
  main,
  dynamic,
  sqlReview,
}: {
  main: Record<string, unknown>;
  dynamic: Record<string, unknown>;
  sqlReview: Record<string, unknown>;
}) {
  return { dynamic, "sql-review": sqlReview, ...main };
}

const resources = {
  "en-US": {
    translation: buildTranslation({
      main: enUS,
      dynamic: enUSDynamic,
      sqlReview: enUSSQLReview,
    }),
  },
  "zh-CN": {
    translation: buildTranslation({
      main: zhCN,
      dynamic: zhCNDynamic,
      sqlReview: zhCNSQLReview,
    }),
  },
  "es-ES": {
    translation: buildTranslation({
      main: esES,
      dynamic: esESDynamic,
      sqlReview: esESSQLReview,
    }),
  },
  "ja-JP": {
    translation: buildTranslation({
      main: jaJP,
      dynamic: jaJPDynamic,
      sqlReview: jaJPSQLReview,
    }),
  },
  "vi-VN": {
    translation: buildTranslation({
      main: viVN,
      dynamic: viVNDynamic,
      sqlReview: viVNSQLReview,
    }),
  },
  "ar-SA": {
    translation: buildTranslation({
      main: arSA,
      dynamic: arSADynamic,
      sqlReview: arSASQLReview,
    }),
  },
};

const i18n: import("i18next").i18n = i18next.createInstance();

export const i18nReady = i18n.use(initReactI18next).init({
  resources,
  lng: getLocale(),
  fallbackLng: "en-US",
  interpolation: {
    escapeValue: false,
  },
  initAsync: false,
});

export default i18n;
