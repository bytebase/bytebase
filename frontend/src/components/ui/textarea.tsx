import * as stylex from "@stylexjs/stylex";
import type { VariantProps } from "class-variance-authority";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";
import {
  type ControlSize,
  controlMultilineSizeStyle,
  controlSize,
} from "./styles.stylex";
import { textFieldVariants } from "./text-field";

const initialRows = { reason: 2, description: 4, code: 8 } as const;

type TextareaProps = Omit<ComponentProps<"textarea">, "size"> & {
  size?: ControlSize;
  usage?: NonNullable<VariantProps<typeof textFieldVariants>["multiline"]>;
};

function Textarea({
  className,
  size = "md",
  usage = "description",
  rows = initialRows[usage],
  ref,
  style,
  ...props
}: TextareaProps) {
  const stylexProps = stylex.props(controlMultilineSizeStyle(size));
  // Native content sizing ignores rows. Include both borders and padding in the line bounds.
  const inset = 2 * (controlSize[size].paddingBlock + 1);
  const bounds =
    usage === "reason"
      ? {
          minHeight: `calc(${rows}lh + ${inset}px)`,
          maxHeight: `calc(6lh + ${inset}px)`,
        }
      : undefined;
  return (
    <textarea
      {...props}
      ref={ref}
      rows={rows}
      className={cn(
        textFieldVariants({ multiline: usage }),
        stylexProps.className,
        className
      )}
      style={{ ...stylexProps.style, ...bounds, ...style }}
    />
  );
}

export type { TextareaProps };
export { Textarea };
