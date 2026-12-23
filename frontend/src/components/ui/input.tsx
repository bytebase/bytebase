import { Input as BaseInput } from "@base-ui/react/input";
import * as stylex from "@stylexjs/stylex";
import { cva } from "class-variance-authority";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";
import { type ControlSize, controlSizeStyle } from "./styles.stylex";

const inputVariants = cva(
  cn(
    "flex w-full rounded-xs border border-control-outline bg-transparent text-main transition-colors",
    "placeholder:text-control-placeholder",
    "aria-invalid:border-error aria-invalid:focus:border-error",
    "focus:outline-hidden focus:ring-2 focus:ring-accent focus:ring-offset-1",
    "disabled:cursor-not-allowed disabled:bg-control-bg disabled:opacity-50",
    "read-only:cursor-default read-only:bg-control-bg"
  )
);

type InputProps = Omit<ComponentProps<"input">, "size"> & {
  size?: ControlSize;
};

function Input({ className, size = "md", ref, style, ...props }: InputProps) {
  const stylexProps = stylex.props(controlSizeStyle(size));
  return (
    <BaseInput
      {...props}
      ref={ref}
      className={cn(inputVariants(), stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
    />
  );
}

export type { InputProps };
export { Input };
