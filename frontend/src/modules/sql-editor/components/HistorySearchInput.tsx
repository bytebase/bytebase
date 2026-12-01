import { X } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/ui/search-input";
import { controlSize } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";

interface Props {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  className?: string;
}

export function HistorySearchInput({
  value,
  onChange,
  placeholder,
  className,
}: Props) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement>(null);
  const [hasValue, setHasValue] = useState(Boolean(value));
  const [clearVersion, setClearVersion] = useState(0);

  useLayoutEffect(() => {
    setHasValue(Boolean(value));
  }, [value]);

  useLayoutEffect(() => {
    if (clearVersion > 0) inputRef.current?.focus();
  }, [clearVersion]);

  return (
    <div className={cn("relative w-full", className)}>
      <SearchInput
        key={clearVersion}
        ref={inputRef}
        size="sm"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onInput={(e) => setHasValue(Boolean(e.currentTarget.value))}
        onPaste={(e) => {
          const text = e.clipboardData.getData("text/plain");
          if (!/[\r\n\t]/.test(text)) return;
          e.preventDefault();

          const input = e.currentTarget;
          const start = input.selectionStart ?? input.value.length;
          const end = input.selectionEnd ?? start;
          const normalized = text.replace(/\s+/g, " ");
          const next =
            input.value.slice(0, start) + normalized + input.value.slice(end);

          // Feed the shared input's change path so paste uses its single debounce.
          Object.getOwnPropertyDescriptor(
            HTMLInputElement.prototype,
            "value"
          )?.set?.call(input, next);
          input.dispatchEvent(new Event("input", { bubbles: true }));
          input.setSelectionRange(
            start + normalized.length,
            start + normalized.length
          );
        }}
        placeholder={placeholder ?? t("common.type-to-search")}
        style={{ paddingInlineEnd: "2rem" }}
      />
      {hasValue && (
        <Button
          appearance="secondary"
          size="xs"
          type="button"
          data-clear-search
          aria-label={t("common.clear")}
          onClick={() => {
            // A clear also cancels raw edits not yet emitted by SearchInput.
            setClearVersion((version) => version + 1);
            setHasValue(false);
            onChange("");
          }}
          className="absolute right-0.5 top-1/2 -translate-y-1/2 text-control-placeholder hover:text-control"
        >
          <X size={controlSize.xs.iconSize} />
        </Button>
      )}
    </div>
  );
}
