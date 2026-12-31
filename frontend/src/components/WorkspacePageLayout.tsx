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
  horizontalOverflow: {
    overflowX: "visible",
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

type WorkspacePageLayoutProps = ComponentProps<"div"> & {
  allowHorizontalOverflow?: boolean;
  padding?: "page" | "flush";
  paddedSections?: boolean;
};

function WorkspacePageLayout({
  className,
  allowHorizontalOverflow = false,
  padding = "page",
  paddedSections = false,
  ref,
  style,
  ...props
}: WorkspacePageLayoutProps) {
  const stylexProps = stylex.props(
    styles.root,
    paddedSections && pageStyles.paddedSections,
    padding === "page" && pageStyles.padding,
    allowHorizontalOverflow && styles.horizontalOverflow
  );
  return (
    <div
      ref={ref}
      data-slot="workspace-page-layout"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

type WorkspacePageToolbarProps = ComponentProps<"div"> & {
  align?: "start" | "end" | "between";
};

function WorkspacePageToolbar({
  align = "between",
  className,
  ref,
  style,
  ...props
}: WorkspacePageToolbarProps) {
  const stylexProps = stylex.props(
    pageStyles.toolbar,
    align === "start" && styles.toolbarStart,
    align === "end" && styles.toolbarEnd,
    align === "between" && styles.toolbarBetween
  );
  return (
    <div
      ref={ref}
      data-slot="workspace-page-toolbar"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

function WorkspacePageContent({
  className,
  ref,
  style,
  ...props
}: ComponentProps<"div">) {
  const stylexProps = stylex.props(styles.content);
  return (
    <div
      ref={ref}
      data-slot="workspace-page-content"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

function WorkspacePageFooter({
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
      data-slot="workspace-page-footer"
      className={cn(stylexProps.className, className)}
      style={{ ...stylexProps.style, ...style }}
      {...props}
    />
  );
}

type WorkspacePageInfoProps = Omit<AlertProps, "onDismiss" | "variant"> & {
  variant?: Extract<AlertProps["variant"], "info" | "warning" | "error">;
};

function WorkspacePageInfo({
  variant = "info",
  ...props
}: WorkspacePageInfoProps) {
  return <Alert role="note" variant={variant} {...props} />;
}

export {
  WorkspacePageContent,
  WorkspacePageFooter,
  WorkspacePageInfo,
  WorkspacePageLayout,
  WorkspacePageToolbar,
};
