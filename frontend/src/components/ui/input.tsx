import { Input as BaseInput } from "@base-ui/react/input";
import * as stylex from "@stylexjs/stylex";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";
import { type ControlSize, controlSizeStyle } from "./styles.stylex";
import { textFieldVariants } from "./text-field";

type InputProps = Omit<ComponentProps<"input">, "size"> & {
  size?: ControlSize;
};

function Input({ className, size = "md", ref, style, ...props }: InputProps) {
  const stylexProps = stylex.props(controlSizeStyle(size));
  return (
    <BaseInput
      {...props}
      ref={ref}
      className={cn(textFieldVariants(), stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
    />
  );
}

export type { InputProps };
export { Input };
