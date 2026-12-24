import { Check, Copy, LoaderCircle } from "lucide-react";
import { useEffect, useState } from "react";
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
  const [status, setStatus] = useState<"idle" | "pending" | "copied">("idle");
  const pending = status === "pending";
  const copied = status === "copied";

  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setStatus("idle"), 2000);
    return () => clearTimeout(timer);
  }, [copied]);

  const handleCopy = async () => {
    if (pending) return;
    const text = typeof content === "function" ? content() : content;
    if (!text) return;
    setStatus("pending");
    const ok = await writeTextToClipboard(text).catch(() => false);
    setStatus(ok ? "copied" : "idle");
    useAppStore.getState().notify({
      module: "bytebase",
      style: ok ? "SUCCESS" : "CRITICAL",
      title: ok ? t("common.copied") : t("common.copy-failed"),
    });
  };

  const hasText = children !== undefined;
  const resolvedSize =
    size === "default" ? "md" : (size ?? (hasText ? "sm" : "xs"));
  const resolvedAppearance = appearance ?? (hasText ? "outline" : "secondary");
  const accessibleLabel = label ?? t("common.copy");
  const iconSize =
    resolvedSize === "sm"
      ? copyControlIconSize.compactLabel
      : controlSize[resolvedSize].iconSize;
  const Icon = pending ? LoaderCircle : copied ? Check : Copy;
  const iconClassName = cn(
    pending && "animate-spin",
    copied && resolvedAppearance !== "solid" && "text-success"
  );
  const buttonProps = {
    type: "button" as const,
    variant,
    appearance: resolvedAppearance,
    size: resolvedSize,
    disabled,
    "aria-busy": pending || undefined,
    "aria-disabled": pending || undefined,
    onClick: handleCopy,
    className,
  };
  const button = !hasText ? (
    <IconButton
      {...buttonProps}
      icon={Icon}
      iconClassName={iconClassName}
      aria-label={accessibleLabel}
    />
  ) : (
    <Button {...buttonProps} aria-label={label}>
      <Icon
        size={iconSize}
        aria-hidden="true"
        className={cn("shrink-0", iconClassName)}
      />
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
