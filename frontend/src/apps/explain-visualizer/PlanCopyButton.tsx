import { Check, Copy } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { copyControlIconSize } from "@/components/ui/styles.stylex";
import { writeTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { useQueryPlanTranslation } from "./plan-i18n";

/** A copy control that reports the result on itself. */
interface Props {
  /** What to put on the clipboard. */
  readonly content: string;
  /** Names what is being copied, such as "Copy plan". */
  readonly label: string;
  readonly disabled?: boolean;
}

/** How long the outcome stays on the button before it offers the copy again. */
const CONFIRMATION_MS = 2000;

type CopyState = "idle" | "copied" | "failed";

export function PlanCopyButton({ content, label, disabled }: Props) {
  const translate = useQueryPlanTranslation();
  const [state, setState] = useState<CopyState>("idle");
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => () => clearTimeout(timerRef.current), []);

  const copy = useCallback(async () => {
    const ok = await writeTextToClipboard(content);
    setState(ok ? "copied" : "failed");
    clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => setState("idle"), CONFIRMATION_MS);
  }, [content]);

  const outcome =
    state === "idle"
      ? undefined
      : translate(state === "copied" ? "copy.copied" : "copy.failed");

  return (
    <span className="inline-flex items-center">
      <Button
        size="sm"
        appearance="outline"
        disabled={disabled}
        data-testid="plan-copy-button"
        onClick={copy}
        className={cn("bg-background", state === "failed" && "text-error")}
      >
        {state === "copied" ? (
          <Check
            aria-hidden="true"
            size={copyControlIconSize.compactLabel}
            className="text-success"
          />
        ) : (
          <Copy aria-hidden="true" size={copyControlIconSize.compactLabel} />
        )}
        <span className="grid">
          <span
            aria-hidden="true"
            className="invisible col-start-1 row-start-1"
          >
            {label}
          </span>
          <span
            aria-hidden="true"
            className="invisible col-start-1 row-start-1"
          >
            {translate("copy.copied")}
          </span>
          <span
            aria-hidden="true"
            className="invisible col-start-1 row-start-1"
          >
            {translate("copy.failed")}
          </span>
          <span className="col-start-1 row-start-1">{outcome ?? label}</span>
        </span>
      </Button>
      {/* The button's own text already changed; this announces it to a reader
          whose focus is elsewhere on the page. */}
      <span aria-live="polite" className="sr-only">
        {outcome ?? ""}
      </span>
    </span>
  );
}
