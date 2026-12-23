import { Check, Copy } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button, type ButtonProps } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import type { LayerFamily } from "@/components/ui/layer";
import { Tooltip } from "@/components/ui/tooltip";
import { writeTextToClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { controlSize, copyControlIconSize } from "./styles.stylex";

interface CopyButtonProps {
  // The text to copy. Pass a function to defer resolution until click.
  readonly content: string | (() => string);
  // Accessible name. Name what is copied when several copy buttons share a view.
  readonly label?: string;
  readonly size?: ButtonProps["size"];
  readonly variant?: ButtonProps["variant"];
  readonly appearance?: ButtonProps["appearance"];
  readonly disabled?: boolean;
  readonly className?: string;
  readonly tooltipLayer?: LayerFamily;
  // Visible text beside the icon. With it the button needs no tooltip; without
  // it the button is icon-only.
  readonly children?: React.ReactNode;
}

export function CopyButton({
  content,
  label,
  size,
  variant = "default",
  appearance,
  disabled,
  className,
  tooltipLayer,
  children,
}: CopyButtonProps) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => () => clearTimeout(timerRef.current), []);

  const handleCopy = useCallback(async () => {
    const text = typeof content === "function" ? content() : content;
    if (!text) return;
    const ok = await writeTextToClipboard(text);
    useAppStore.getState().notify({
      module: "bytebase",
      style: ok ? "SUCCESS" : "CRITICAL",
      title: ok ? t("common.copied") : t("common.copy-failed"),
    });
    if (!ok) return;
    setCopied(true);
    clearTimeout(timerRef.current);
    timerRef.current = setTimeout(() => setCopied(false), 2000);
  }, [content, t]);

  const hasText = children !== undefined;
  const resolvedSize =
    size === "default" ? "md" : (size ?? (hasText ? "sm" : "xs"));
  const resolvedAppearance = appearance ?? (hasText ? "outline" : "secondary");
  const accessibleLabel = label ?? t("common.copy");
  const iconSize =
    resolvedSize === "sm"
      ? copyControlIconSize.compactLabel
      : controlSize[resolvedSize].iconSize;
  const button = !hasText ? (
    <IconButton
      type="button"
      icon={copied ? Check : Copy}
      iconClassName={cn(
        copied && resolvedAppearance !== "solid" && "text-success"
      )}
      variant={variant}
      appearance={resolvedAppearance}
      size={resolvedSize}
      disabled={disabled}
      onClick={handleCopy}
      aria-label={accessibleLabel}
      className={className}
    />
  ) : (
    <Button
      type="button"
      variant={variant}
      appearance={resolvedAppearance}
      size={resolvedSize}
      disabled={disabled}
      onClick={handleCopy}
      aria-label={label}
      className={className}
    >
      {copied ? (
        // On a solid button the check takes the button's own text color.
        <Check
          size={iconSize}
          aria-hidden="true"
          className={cn(
            "shrink-0",
            resolvedAppearance !== "solid" && "text-success"
          )}
        />
      ) : (
        <Copy size={iconSize} className="shrink-0" aria-hidden="true" />
      )}
      {children}
    </Button>
  );
  if (hasText) return button;
  return (
    <Tooltip
      content={accessibleLabel}
      layer={tooltipLayer}
      render={disabled ? undefined : button}
    >
      {disabled ? button : null}
    </Tooltip>
  );
}
