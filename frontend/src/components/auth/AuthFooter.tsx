import { Check, ChevronDown, Globe } from "lucide-react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import reactI18n from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { emitStorageChangedEvent, setDocumentTitle } from "@/utils";
import { STORAGE_KEY_LANGUAGE } from "@/utils/storage-keys";

type LanguageOption = {
  readonly label: string;
  readonly value: string;
};

const LANGUAGE_LIST: readonly LanguageOption[] = [
  { label: "English", value: "en-US" },
  { label: "简体中文", value: "zh-CN" },
  { label: "Español", value: "es-ES" },
  { label: "日本語", value: "ja-JP" },
  { label: "Tiếng việt", value: "vi-VN" },
  { label: "العربية", value: "ar-SA" },
];

function resolveLabel(locale: string): string {
  if (locale === "zh-CN" || locale === "zh") return "简体中文";
  if (locale === "es-ES" || locale === "es") return "Español";
  if (locale === "ja-JP" || locale === "ja") return "日本語";
  if (locale === "vi-VN" || locale === "vi") return "Tiếng việt";
  if (locale === "ar-SA" || locale === "ar") return "العربية";
  return "English";
}

function setAppLocale(lang: string) {
  void reactI18n.changeLanguage(lang);
  localStorage.setItem(STORAGE_KEY_LANGUAGE, JSON.stringify(lang));
  emitStorageChangedEvent();
  const route = router.currentRoute.value;
  if (route.title) {
    setDocumentTitle(route.title);
  }
}

type Props = {
  readonly hideCopyright?: boolean;
  readonly className?: string;
};

export function AuthFooter({ hideCopyright, className }: Props) {
  const { i18n: reactI18nInstance } = useTranslation();
  const workspaceLogo = useAppStore((s) => s.workspace?.logo);
  const activeLabel = resolveLabel(reactI18nInstance?.language ?? "en-US");
  const year = new Date().getFullYear();
  const omitCopyright = hideCopyright ?? Boolean(workspaceLogo);

  return (
    <footer
      className={cn(
        "mt-5 flex w-full flex-col items-center gap-y-2 text-center",
        className
      )}
    >
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              appearance="secondary"
              size="sm"
              className="gap-1.5 text-control-light hover:text-main"
            />
          }
        >
          <Globe />
          <span>{activeLabel}</span>
          <ChevronDown className="opacity-70" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="center" className="min-w-36">
          {LANGUAGE_LIST.map((item) => {
            const active = item.label === activeLabel;
            return (
              <DropdownMenuItem
                key={item.value}
                onClick={() => setAppLocale(item.value)}
                className={cn(
                  "justify-between",
                  active && "font-medium text-main"
                )}
              >
                <span>{item.label}</span>
                {active && <Check className="size-3.5 shrink-0 text-accent" />}
              </DropdownMenuItem>
            );
          })}
        </DropdownMenuContent>
      </DropdownMenu>

      {!omitCopyright && (
        <p className="text-xs text-control-light">
          &copy; {year} Bytebase. All rights reserved.
        </p>
      )}
    </footer>
  );
}
