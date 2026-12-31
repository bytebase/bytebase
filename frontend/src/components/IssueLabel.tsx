import { cn } from "@/lib/utils";
import type { Label } from "@/types/proto-es/v1/project_service_pb";
import { colorToHex, hexToRgb } from "@/utils";

const TINT_ALPHA = 0.14;
const MIN_CONTRAST_RATIO = 5;

function srgbToLinear(channel: number): number {
  const c = channel / 255;
  return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}

function relativeLuminance(r: number, g: number, b: number): number {
  return (
    0.2126 * srgbToLinear(r) +
    0.7152 * srgbToLinear(g) +
    0.0722 * srgbToLinear(b)
  );
}

function contrastRatio(l1: number, l2: number): number {
  const lighter = Math.max(l1, l2);
  const darker = Math.min(l1, l2);
  return (lighter + 0.05) / (darker + 0.05);
}

function buildLabelColorStyle(hex: string): {
  backgroundColor: string;
  color: string;
} {
  const [r, g, b] = hexToRgb(hex);
  const bgR = Math.round(r * TINT_ALPHA + 255 * (1 - TINT_ALPHA));
  const bgG = Math.round(g * TINT_ALPHA + 255 * (1 - TINT_ALPHA));
  const bgB = Math.round(b * TINT_ALPHA + 255 * (1 - TINT_ALPHA));
  const bgLum = relativeLuminance(bgR, bgG, bgB);

  let fgR = r;
  let fgG = g;
  let fgB = b;
  // Darken bright label colors so text keeps readable contrast on the tinted pill.
  for (let step = 0; step < 20; step++) {
    if (
      contrastRatio(bgLum, relativeLuminance(fgR, fgG, fgB)) >=
      MIN_CONTRAST_RATIO
    ) {
      break;
    }
    fgR = Math.floor(fgR * 0.82);
    fgG = Math.floor(fgG * 0.82);
    fgB = Math.floor(fgB * 0.82);
  }

  return {
    backgroundColor: `rgb(${bgR} ${bgG} ${bgB})`,
    color: `rgb(${fgR} ${fgG} ${fgB})`,
  };
}

// Team-defined issue labels are round pills so they stay visually distinct
// from Bytebase's square status badges.
export function IssueLabel({
  label,
  className,
}: {
  label: Pick<Label, "value" | "color">;
  className?: string;
}) {
  const hex = label.color ? colorToHex(label.color) : undefined;
  const style = hex ? buildLabelColorStyle(hex) : undefined;

  return (
    <span
      data-slot="issue-label"
      className={cn(
        "inline-flex max-w-full shrink-0 items-center rounded-full px-2 py-0.5 text-xs font-medium leading-4 whitespace-nowrap",
        !style && "bg-control-bg-hover text-control",
        className
      )}
      style={style}
    >
      {label.value}
    </span>
  );
}
