import { Button as BaseButton } from "@base-ui/react/button";
import { cva, type VariantProps } from "class-variance-authority";
import type { ClassValue } from "clsx";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";

const mediumButton =
  "h-8 px-3 text-compact leading-5 gap-1.5 [--button-icon-size:16px]";
const disabledTransparent =
  "disabled:bg-transparent aria-disabled:bg-transparent";

const buttonStyles = cva(
  "bb-button inline-flex items-center justify-center rounded-xs font-medium whitespace-nowrap cursor-pointer transition-colors focus:outline-hidden focus-visible:ring-2 focus-visible:ring-indicator focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50",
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
        outline: "border border-control-border bg-background",
        secondary: "",
        ghost: "bg-transparent",
        link: "underline-offset-4 hover:underline disabled:no-underline aria-disabled:no-underline",
      },
      size: {
        default: mediumButton,
        xs: "h-6 px-1.5 text-xs leading-4 gap-1.5 [--button-icon-size:14px]",
        sm: "h-7 px-2 text-xs leading-4 gap-1.5 [--button-icon-size:16px]",
        md: mediumButton,
        lg: "h-10 px-4 text-sm leading-5 gap-2 [--button-icon-size:20px]",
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
          "disabled:bg-primary-disabled disabled:text-primary-disabled-text disabled:inset-ring disabled:inset-ring-block-border disabled:opacity-100",
          "aria-disabled:bg-primary-disabled aria-disabled:text-primary-disabled-text aria-disabled:inset-ring aria-disabled:inset-ring-block-border aria-disabled:opacity-100",
        ],
      },
      {
        variant: "default",
        appearance: "selected",
        className:
          "bg-choice-bg text-choice-bg-text inset-ring inset-ring-control-outline hover:bg-choice-hover disabled:bg-choice-bg aria-disabled:bg-choice-bg",
      },
      {
        variant: "default",
        appearance: "soft",
        className: [
          "bg-control-bg text-control hover:bg-control-bg-hover hover:text-control-hover",
          "disabled:bg-control-bg disabled:text-control aria-disabled:bg-control-bg aria-disabled:text-control",
        ],
      },
      {
        variant: "default",
        appearance: "soft-accent",
        className:
          "bg-accent/10 text-accent hover:bg-accent/15 disabled:bg-accent/10 aria-disabled:bg-accent/10",
      },
      {
        variant: "default",
        appearance: "outline",
        className: [
          "text-control hover:bg-control-bg hover:border-control-outline hover:text-main",
          "disabled:bg-background disabled:border-control-border disabled:text-control",
          "aria-disabled:bg-background aria-disabled:border-control-border aria-disabled:text-control",
        ],
      },
      {
        variant: "default",
        appearance: ["secondary", "ghost"],
        className: ["text-control hover:bg-control-bg", disabledTransparent],
      },
      {
        variant: "default",
        appearance: "link",
        className: "text-accent",
      },
      {
        variant: "destructive",
        appearance: ["solid", "selected"],
        className: [
          "bg-error text-error-text hover:bg-error-hover hover:text-error-hover-text",
          "disabled:bg-error disabled:text-error-text aria-disabled:bg-error aria-disabled:text-error-text",
        ],
      },
      {
        variant: "destructive",
        appearance: ["soft", "soft-accent"],
        className:
          "bg-error/10 text-error hover:bg-error/15 disabled:bg-error/10 aria-disabled:bg-error/10",
      },
      {
        variant: "destructive",
        appearance: "outline",
        className: [
          "border-error text-error hover:bg-error hover:text-error-text",
          disabledTransparent,
          "disabled:text-error aria-disabled:text-error",
        ],
      },
      {
        variant: "destructive",
        appearance: ["secondary", "ghost"],
        className: ["text-error hover:bg-error/10", disabledTransparent],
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
