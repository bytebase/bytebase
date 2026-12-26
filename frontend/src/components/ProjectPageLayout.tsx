import * as stylex from "@stylexjs/stylex";
import type { ComponentProps } from "react";
import { cn } from "@/lib/utils";
import { Alert, type AlertProps } from "./ui/alert";
import { pageStyles } from "./ui/styles.stylex";

const styles = stylex.create({
  root: {
    display: "flex",
    flexDirection: "column",
    overflowX: "clip",
    paddingBlock: 16,
    rowGap: 16,
    width: "100%",
  },
  content: {
    minWidth: 0,
  },
  footer: {
    marginTop: 16,
  },
  toolbarStart: {
    justifyContent: "flex-start",
  },
  toolbarEnd: {
    justifyContent: "flex-end",
  },
  toolbarBetween: {
    justifyContent: "space-between",
  },
});

function ProjectPageLayout({
  className,
  ref,
  style,
  ...props
}: ComponentProps<"div">) {
  const stylexProps = stylex.props(styles.root, pageStyles.padding);
  return (
    <div
      ref={ref}
      data-slot="project-page-layout"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

type ProjectPageToolbarProps = ComponentProps<"div"> & {
  align?: "start" | "end" | "between";
};

function ProjectPageToolbar({
  align = "between",
  className,
  ref,
  style,
  ...props
}: ProjectPageToolbarProps) {
  const stylexProps = stylex.props(
    pageStyles.toolbar,
    align === "start" && styles.toolbarStart,
    align === "end" && styles.toolbarEnd,
    align === "between" && styles.toolbarBetween
  );
  return (
    <div
      ref={ref}
      data-slot="project-page-toolbar"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

type ProjectPageInfoProps = Omit<AlertProps, "onDismiss" | "variant"> & {
  variant?: Extract<AlertProps["variant"], "info" | "warning" | "error">;
};

function ProjectPageInfo({ variant = "info", ...props }: ProjectPageInfoProps) {
  return <Alert role="note" variant={variant} {...props} />;
}

function ProjectPageContent({
  className,
  ref,
  style,
  ...props
}: ComponentProps<"div">) {
  const stylexProps = stylex.props(styles.content);
  return (
    <div
      ref={ref}
      data-slot="project-page-content"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

function ProjectPageFooter({
  nested = true,
  className,
  ref,
  style,
  ...props
}: ComponentProps<"div"> & { nested?: boolean }) {
  const stylexProps = stylex.props(nested && styles.footer);
  return (
    <div
      ref={ref}
      data-slot="project-page-footer"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

export {
  ProjectPageContent,
  ProjectPageFooter,
  ProjectPageInfo,
  ProjectPageLayout,
  ProjectPageToolbar,
};
