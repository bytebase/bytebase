import { cva } from "class-variance-authority";

export const textFieldVariants = cva(
  [
    "flex w-full rounded-xs border border-control-outline bg-transparent text-main transition-colors",
    "placeholder:text-control-placeholder aria-invalid:border-error field-focus",
    "read-only:bg-control-bg",
    "disabled:cursor-not-allowed disabled:bg-control-bg disabled:opacity-50",
  ],
  {
    variants: {
      multiline: {
        description: "resize-y read-only:resize-none",
        reason:
          "field-sizing-content min-w-0 resize-y supports-[field-sizing:content]:resize-none overflow-y-auto",
        code: "font-mono resize-y read-only:resize-none",
      },
    },
  }
);
