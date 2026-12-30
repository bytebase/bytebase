import { Check, X } from "lucide-react";
import type { MouseEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";

export const multiSelectRowClassName =
  "data-selected:bg-choice-bg aria-selected:bg-choice-bg";

// The option owns the selection and keyboard interaction. The square is decorative.
export function MultiSelectIndicator() {
  return (
    <span
      aria-hidden
      data-slot="multi-select-indicator"
      className="flex size-4 shrink-0 items-center justify-center rounded-xs border border-control-outline group-aria-selected/option:border-choice group-aria-selected/option:bg-choice group-aria-selected/option:text-choice-text"
    >
      <Check className="invisible size-3 group-aria-selected/option:visible" />
    </span>
  );
}

export function SelectionChip({
  name,
  children,
  onRemove,
}: {
  name: string;
  children: ReactNode;
  onRemove?: (event: MouseEvent<HTMLButtonElement>) => void;
}) {
  const { t } = useTranslation();
  const action = `${t("common.remove")} ${name}`;
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-1 rounded-xs bg-control-bg px-1.5 py-0.5 text-xs">
      <span className="min-w-0 truncate" title={name}>
        {children}
      </span>
      {onRemove && (
        <button
          type="button"
          aria-label={action}
          title={action}
          className="inline-flex size-4 shrink-0 items-center justify-center rounded-xs hover:text-error focus-visible:ring-2 focus-visible:ring-indicator"
          onPointerDown={(event) => event.stopPropagation()}
          onMouseDown={(event) => event.stopPropagation()}
          onKeyDown={(event) => event.stopPropagation()}
          onClick={(event) => {
            event.stopPropagation();
            event.currentTarget
              .closest<HTMLElement>(
                '[role="combobox"], [data-slot="combobox-trigger"]'
              )
              ?.focus();
            onRemove(event);
          }}
        >
          <X className="size-3" />
        </button>
      )}
    </span>
  );
}
