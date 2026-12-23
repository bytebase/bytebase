import { Button as BaseButton } from "@base-ui/react/button";
import { cva, type VariantProps } from "class-variance-authority";
import type { ClassValue } from "clsx";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

const buttonStyles = cva(
  "inline-flex items-center justify-center rounded-xs font-medium whitespace-nowrap cursor-pointer transition-colors focus:outline-hidden focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50",
  {
    variants: {
      variant: {
        default: "",
        destructive: "",
      },
      appearance: {
        solid: "",
        selected: "",
        soft: "",
        "soft-accent": "",
        outline: "border border-control-border bg-transparent",
        secondary: "",
        ghost: "bg-transparent",
        link: "underline-offset-4 hover:underline",
      },
      size: {
        // `default` is an alias for `md` — both render identically.
        default: "h-9 px-3 text-sm leading-5 gap-2",
        xs: "h-6 px-1.5 text-xs leading-4 gap-1.5",
        sm: "h-7 px-2 text-xs leading-4 gap-1.5",
        md: "h-9 px-3 text-sm leading-5 gap-2",
        lg: "h-10 px-4 text-sm leading-5 gap-2",
      },
    },
    compoundVariants: [
      {
        variant: "default",
        appearance: "solid",
        className: [
          "bg-primary text-primary-text",
          "hover:bg-primary-hover hover:text-primary-hover-text",
          "active:bg-primary-pressed active:text-primary-pressed-text",
          "disabled:bg-primary-disabled disabled:text-primary-disabled-text disabled:opacity-100",
          "aria-disabled:bg-primary-disabled aria-disabled:text-primary-disabled-text aria-disabled:opacity-100",
        ],
      },
      {
        variant: "default",
        appearance: "selected",
        className:
          "bg-selected text-selected-text inset-ring inset-ring-selected-text enabled:hover:bg-selected-hover",
      },
      {
        variant: "default",
        appearance: "soft",
        className:
          "bg-control-bg text-control hover:bg-control-bg-hover hover:text-control-hover",
      },
      {
        variant: "default",
        appearance: "soft-accent",
        className: "bg-accent/10 text-accent hover:bg-accent/15",
      },
      {
        variant: "default",
        appearance: "outline",
        className: "text-control hover:bg-control-bg",
      },
      {
        variant: "default",
        appearance: ["secondary", "ghost"],
        className: "text-control hover:bg-control-bg",
      },
      {
        variant: "default",
        appearance: "link",
        className: "text-accent",
      },
      {
        variant: "destructive",
        appearance: ["solid", "selected"],
        className:
          "bg-error text-error-text hover:bg-error-hover hover:text-error-hover-text",
      },
      {
        variant: "destructive",
        appearance: ["soft", "soft-accent"],
        className: "bg-error/10 text-error hover:bg-error/15",
      },
      {
        variant: "destructive",
        appearance: "outline",
        className:
          "border-error text-error hover:bg-error hover:text-error-text",
      },
      {
        variant: "destructive",
        appearance: "secondary",
        className: "text-error hover:bg-error/10",
      },
      {
        variant: "destructive",
        appearance: "ghost",
        className: "text-error hover:bg-error/10",
      },
      {
        variant: "destructive",
        appearance: "link",
        className: "text-error",
      },
    ],
    defaultVariants: {
      variant: "default",
      appearance: "solid",
      size: "default",
    },
  }
);

type ButtonIntent = NonNullable<VariantProps<typeof buttonStyles>["variant"]>;
type ButtonAppearance = NonNullable<
  VariantProps<typeof buttonStyles>["appearance"]
>;
type ButtonSize = VariantProps<typeof buttonStyles>["size"];

type ButtonVariantProps = {
  variant?: ButtonIntent;
  appearance?: ButtonAppearance;
  size?: ButtonSize;
  class?: ClassValue;
  className?: ClassValue;
};

function buttonVariants({
  class: classValue,
  className,
  variant = "default",
  appearance = "solid",
  size = "default",
}: ButtonVariantProps = {}) {
  return cn(buttonStyles({ variant, appearance, size }), classValue, className);
}

type ButtonProps = Omit<ComponentProps<"button">, "className"> &
  ButtonVariantProps;

function Button({
  class: classValue,
  className,
  variant,
  appearance,
  size = "default",
  ref,
  style,
  ...props
}: ButtonProps) {
  return (
    <BaseButton
      {...props}
      ref={ref}
      className={buttonVariants({
        class: classValue,
        className,
        size,
        variant,
        appearance,
      })}
      style={style}
    />
  );
}

export type { ButtonProps };
export { Button, buttonVariants };
