import * as stylex from "@stylexjs/stylex";
import type { LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";
import { Button, type ButtonProps } from "./button";
import {
  type ControlSize,
  controlSize,
  iconButtonSizeStyle,
} from "./styles.stylex";

type IconButtonProps = Omit<ButtonProps, "children" | "size"> & {
  icon: LucideIcon;
  iconClassName?: string;
  size?: ControlSize;
  "aria-label": string;
};

export function IconButton({
  icon: Icon,
  iconClassName,
  size = "sm",
  appearance = "secondary",
  className,
  style,
  ...props
}: IconButtonProps) {
  const sizeProps = stylex.props(iconButtonSizeStyle(size));
  return (
    <Button
      {...props}
      size={size}
      appearance={appearance}
      className={cn(sizeProps.className, className)}
      style={{ ...sizeProps.style, ...style }}
    >
      <Icon
        size={controlSize[size].iconSize}
        className={cn("shrink-0", iconClassName)}
        aria-hidden="true"
      />
    </Button>
  );
}
