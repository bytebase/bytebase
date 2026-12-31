import * as stylex from "@stylexjs/stylex";
import type { LucideIcon } from "lucide-react";
import { isValidElement, type ReactElement } from "react";
import { cn } from "@/lib/utils";
import { Button, type ButtonProps } from "./button";
import {
  type ControlSize,
  controlSize,
  iconButtonSizeStyle,
} from "./styles.stylex";
import { Tooltip } from "./tooltip";

type IconButtonProps = Omit<ButtonProps, "children" | "size"> & {
  icon: LucideIcon | ReactElement;
  iconClassName?: string;
  tooltip?: boolean;
  size?: ControlSize;
  "aria-label": string;
};

export function IconButton({
  icon: Icon,
  iconClassName,
  tooltip,
  size = "sm",
  appearance = "secondary",
  className,
  style,
  ...props
}: IconButtonProps) {
  const sizeProps = stylex.props(iconButtonSizeStyle(size));
  const { iconSize } = controlSize[size];
  const button = (
    <Button
      {...props}
      size={size}
      appearance={appearance}
      className={cn(sizeProps.className, className)}
      style={{ ...sizeProps.style, ...style }}
    >
      {isValidElement(Icon) ? (
        <span
          aria-hidden="true"
          className={cn(
            "inline-flex shrink-0 items-center justify-center",
            iconClassName
          )}
          style={{ width: iconSize, height: iconSize }}
        >
          {Icon}
        </span>
      ) : (
        <Icon
          size={iconSize}
          className={cn("shrink-0", iconClassName)}
          aria-hidden="true"
        />
      )}
    </Button>
  );
  if (!tooltip) return button;
  return (
    <Tooltip content={props["aria-label"]} render={button}>
      {null}
    </Tooltip>
  );
}
