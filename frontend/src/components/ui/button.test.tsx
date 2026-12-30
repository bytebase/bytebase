import { describe, expect, test } from "vitest";
import { buttonVariants } from "./button";

describe("buttonVariants", () => {
  test.each([
    ["xs", 14, "gap-1.5"],
    ["sm", 16, "gap-1.5"],
    ["default", 16, "gap-1.5"],
    ["md", 16, "gap-1.5"],
    ["lg", 20, "gap-2"],
  ] as const)("sets the %s command icon size and gap", (size, pixels, gap) => {
    expect(buttonVariants({ size }).split(" ")).toEqual(
      expect.arrayContaining(["bb-button", `[--button-icon-size:${pixels}px]`, gap])
    );
  });

  test.each([
    ["default", "ghost", "bg-transparent"],
    ["default", "secondary", "bg-transparent"],
    ["default", "outline", "bg-background"],
    ["default", "soft", "bg-control-bg"],
    ["default", "soft-accent", "bg-accent/10"],
    ["default", "selected", "bg-choice-bg"],
    ["destructive", "solid", "bg-error"],
    ["destructive", "outline", "bg-transparent"],
    ["destructive", "ghost", "bg-transparent"],
    ["destructive", "soft", "bg-error/10"],
  ] as const)("locks the %s %s resting fill while disabled", (variant, appearance, fill) => {
    const classes = buttonVariants({ variant, appearance }).split(" ");
    expect(classes).toContain(`disabled:${fill}`);
    expect(classes).toContain(`aria-disabled:${fill}`);
  });

  test("uses a persistent accent tint for soft accent buttons", () => {
    const classes = buttonVariants({ appearance: "soft-accent" }).split(" ");

    expect(classes).toEqual(
      expect.arrayContaining([
        "bg-accent/10",
        "text-accent",
        "hover:bg-accent/15",
      ])
    );
    expect(classes).not.toContain("bg-transparent");
    expect(classes).not.toContain("border");
    expect(classes).not.toContain("text-accent-text");
  });

  test("retains error semantics for destructive soft accent buttons", () => {
    const classes = buttonVariants({
      variant: "destructive",
      appearance: "soft-accent",
    }).split(" ");

    expect(classes).toEqual(
      expect.arrayContaining([
        "bg-error/10",
        "text-error",
        "hover:bg-error/15",
      ])
    );
    expect(classes).not.toContain("bg-accent/10");
    expect(classes).not.toContain("text-accent");
    expect(classes).not.toContain("border");
  });

  test("pairs primary action fills and labels independently of the text palette", () => {
    const classes = buttonVariants().split(" ");

    expect(classes).toEqual(
      expect.arrayContaining([
        "bg-primary",
        "text-primary-text",
        "hover:bg-primary-hover",
        "hover:text-primary-hover-text",
        "active:bg-primary-pressed",
        "active:text-primary-pressed-text",
        "disabled:bg-primary-disabled",
        "disabled:text-primary-disabled-text",
        "disabled:opacity-100",
        "aria-disabled:bg-primary-disabled",
        "aria-disabled:text-primary-disabled-text",
        "aria-disabled:opacity-100",
      ])
    );
    expect(classes).not.toContain("disabled:opacity-50");
    expect(classes).not.toContain("bg-main");
  });

  test("keeps selected controls distinct from primary actions", () => {
    const classes = buttonVariants({ appearance: "selected" }).split(" ");

    expect(classes).toEqual(
      expect.arrayContaining([
        "bg-choice-bg",
        "text-choice-bg-text",
        "hover:bg-choice-hover",
        "inset-ring-control-outline",
      ])
    );
    expect(classes).not.toContain("bg-primary");
    expect(classes).not.toContain("bg-accent");
  });

  test("uses a neutral ghost appearance without a resting fill or border", () => {
    const classes = buttonVariants({ appearance: "ghost" }).split(" ");

    expect(classes).toContain("bg-transparent");
    expect(classes).toContain("text-control");
    expect(classes).toContain("hover:bg-control-bg");
    expect(classes).not.toContain("text-accent");
    expect(classes).not.toContain("border");
    expect(classes).not.toContain("bg-accent");
    expect(classes).not.toContain("text-accent-text");
    expect(classes).not.toContain("hover:underline");
  });

  test("uses the foreground paired with each destructive fill", () => {
    const solid = buttonVariants({ variant: "destructive" }).split(" ");
    const outline = buttonVariants({
      variant: "destructive",
      appearance: "outline",
    }).split(" ");

    expect(solid).toEqual(
      expect.arrayContaining([
        "bg-error",
        "text-error-text",
        "hover:bg-error-hover",
        "hover:text-error-hover-text",
        "disabled:text-error-text",
        "aria-disabled:text-error-text",
      ])
    );
    expect(outline).toEqual(
      expect.arrayContaining([
        "text-error",
        "hover:bg-error",
        "hover:text-error-text",
        "disabled:text-error",
        "aria-disabled:text-error",
      ])
    );
  });

  test("uses error semantics for destructive ghost buttons", () => {
    const classes = buttonVariants({
      variant: "destructive",
      appearance: "ghost",
    }).split(" ");

    expect(classes).toContain("bg-transparent");
    expect(classes).toContain("text-error");
    expect(classes).toContain("hover:bg-error/10");
    expect(classes).not.toContain("text-accent");
    expect(classes).not.toContain("border");
  });

  test("uses a borderless tinted surface for soft buttons", () => {
    const neutral = buttonVariants({ appearance: "soft" }).split(" ");
    expect(neutral).toEqual(
      expect.arrayContaining([
        "bg-control-bg",
        "text-control",
        "hover:bg-control-bg-hover",
        "hover:text-control-hover",
      ])
    );
    expect(neutral).not.toContain("border");

    const destructive = buttonVariants({
      variant: "destructive",
      appearance: "soft",
    }).split(" ");
    expect(destructive).toEqual(
      expect.arrayContaining([
        "bg-error/10",
        "text-error",
        "hover:bg-error/15",
      ])
    );
    expect(destructive).not.toContain("border");
  });

  test.each([
    ["default", "h-8", "px-3", "text-compact", "gap-1.5"],
    ["xs", "h-6", "px-1.5", "text-xs", "gap-1.5"],
    ["sm", "h-7", "px-2", "text-xs", "gap-1.5"],
    ["md", "h-8", "px-3", "text-compact", "gap-1.5"],
    ["lg", "h-10", "px-4", "text-sm", "gap-2"],
  ] as const)(
    "preserves the %s size and interaction contracts for ghost buttons",
    (size, height, padding, text, gap) => {
      const classes = buttonVariants({ appearance: "ghost", size }).split(" ");

      expect(classes).toEqual(
        expect.arrayContaining([
          height,
          padding,
          text,
          gap,
          "focus-visible:ring-2",
          "focus-visible:ring-indicator",
          "focus-visible:ring-offset-2",
          "focus-visible:ring-offset-background",
          "disabled:cursor-not-allowed",
          "disabled:opacity-50",
        ])
      );
    }
  );

  test("keeps sizing overridable for class-helper consumers", () => {
    const className = buttonVariants({ className: "size-8 p-0" });

    expect(className).toContain("size-8");
    expect(className).toContain("p-0");
    expect(className).not.toContain("h-8");
    expect(className).not.toContain("px-3");
  });

  test("preserves an explicit content-sized body-text control contract", () => {
    const className = buttonVariants({
      size: "md",
      className: "h-auto gap-1 px-1.5 py-0.5 text-sm",
    });

    expect(className).toContain("h-auto");
    expect(className).toContain("gap-1");
    expect(className).toContain("px-1.5");
    expect(className).toContain("py-0.5");
    expect(className).toContain("text-sm");
    expect(className).not.toContain("h-8");
    expect(className).not.toContain("text-compact");
    expect(className).not.toContain("gap-1.5");
    expect(className).not.toContain("gap-2");
    expect(className).not.toContain("px-3");
  });
});
