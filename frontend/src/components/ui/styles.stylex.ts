import * as stylex from "@stylexjs/stylex";

export const typography = {
  overlayTitle: "text-lg font-semibold",
  groupLabel: "text-xs font-medium",
  resultValue: "font-mono text-sm font-normal",
} as const;

export const tableStyles = stylex.create({
  cellContent: {
    minHeight: 24,
  },
});

export const controlSize = {
  xs: {
    height: 24,
    minHeight: 24,
    paddingInline: 6,
    paddingBlock: 4,
    gap: 6,
    iconSize: 14,
  },
  sm: {
    height: 28,
    minHeight: 28,
    paddingInline: 8,
    paddingBlock: 6,
    gap: 6,
    iconSize: 16,
  },
  md: {
    height: 36,
    minHeight: 36,
    paddingInline: 12,
    paddingBlock: 8,
    gap: 8,
    iconSize: 16,
  },
  lg: {
    height: 40,
    minHeight: 40,
    paddingInline: 16,
    paddingBlock: 8,
    gap: 8,
    iconSize: 20,
  },
} as const;

export type ControlSize = keyof typeof controlSize;

export const copyControlIconSize = {
  compactLabel: controlSize.xs.iconSize,
  menu: controlSize.sm.iconSize,
} as const;

export const agentControlIconSize = {
  compactLabel: 14,
  standardLabel: controlSize.md.iconSize,
  utility: controlSize.sm.iconSize,
  launcher: controlSize.lg.iconSize,
} as const;

export const agentComposerSize = {
  expandedMinWidth: 768,
  expandedInputHeight: 96,
} as const;

const iconButtonStyles = stylex.create({
  base: { paddingInline: 0, flexShrink: 0 },
  xs: { width: 24 },
  sm: { width: 28 },
  md: { width: 36 },
  lg: { width: 40 },
});

export function iconButtonSizeStyle(size: ControlSize) {
  return [iconButtonStyles.base, iconButtonStyles[size]];
}

interface ControlSizeOptions {
  gap?: boolean;
  paddingInline?: boolean;
}

const controlHeightStyles = stylex.create({
  xs: {
    height: 24,
  },
  sm: {
    height: 28,
  },
  md: {
    height: 36,
  },
  lg: {
    height: 40,
  },
});

const controlMinHeightStyles = stylex.create({
  xs: {
    minHeight: 24,
  },
  sm: {
    minHeight: 28,
  },
  md: {
    minHeight: 36,
  },
  lg: {
    minHeight: 40,
  },
});

const controlPaddingInlineStyles = stylex.create({
  xs: {
    paddingInline: 6,
  },
  sm: {
    paddingInline: 8,
  },
  md: {
    paddingInline: 12,
  },
  lg: {
    paddingInline: 16,
  },
});

const controlTextStyles = stylex.create({
  xs: {
    fontSize: "var(--text-xs)",
    lineHeight: "var(--text-xs--line-height)",
  },
  sm: {
    fontSize: "var(--text-xs)",
    lineHeight: "var(--text-xs--line-height)",
  },
  md: {
    fontSize: "var(--text-sm)",
    lineHeight: "var(--text-sm--line-height)",
  },
  lg: {
    fontSize: "var(--text-sm)",
    lineHeight: "var(--text-sm--line-height)",
  },
});

const controlGapStyles = stylex.create({
  xs: {
    columnGap: 6,
  },
  sm: {
    columnGap: 6,
  },
  md: {
    columnGap: 8,
  },
  lg: {
    columnGap: 8,
  },
});

const controlMultilinePaddingStyles = stylex.create({
  xs: {
    paddingBlock: 4,
    paddingInline: 6,
  },
  sm: {
    paddingBlock: 6,
    paddingInline: 8,
  },
  md: {
    paddingBlock: 8,
    paddingInline: 12,
  },
  lg: {
    paddingBlock: 8,
    paddingInline: 16,
  },
});

export function controlSizeStyle(
  size: ControlSize,
  { gap, paddingInline = true }: ControlSizeOptions = {}
) {
  return [
    controlHeightStyles[size],
    paddingInline && controlPaddingInlineStyles[size],
    controlTextStyles[size],
    gap && controlGapStyles[size],
  ];
}

export function controlMinHeightStyle(
  size: ControlSize,
  { gap, paddingInline = true }: ControlSizeOptions = {}
) {
  return [
    controlMinHeightStyles[size],
    paddingInline && controlPaddingInlineStyles[size],
    controlTextStyles[size],
    gap && controlGapStyles[size],
  ];
}

export function controlMultilineSizeStyle(size: ControlSize) {
  return [controlMultilinePaddingStyles[size], controlTextStyles[size]];
}

const formStyles = stylex.create({
  controlGroup: {
    display: "flex",
    flexDirection: "column",
    rowGap: 8,
  },
  controlRow: {
    alignItems: "center",
    columnGap: 8,
    display: "flex",
    width: "100%",
  },
  field: {
    display: "flex",
    flexDirection: "column",
    rowGap: 6,
  },
  fieldSectionGap: {
    rowGap: 16,
  },
  fieldHorizontal: {
    alignItems: "start",
    columnGap: 16,
    display: "grid",
    gridTemplateColumns: "224px minmax(0, 1fr)",
    rowGap: 0,
  },
  fieldControl: {
    display: "flex",
    flexDirection: "column",
    minWidth: 0,
    rowGap: 6,
  },
  fieldGroup: {
    display: "flex",
    flexDirection: "column",
    rowGap: 24,
  },
  fieldGroupCompact: {
    rowGap: 16,
  },
  fieldHeader: {
    display: "flex",
    flexDirection: "column",
    rowGap: 0,
  },
  fieldTitle: {
    color: "rgb(var(--color-main))",
    fontSize: "var(--text-base)",
    fontWeight: "var(--font-weight-semibold)",
    lineHeight: "var(--text-base--line-height)",
  },
  fieldDescription: {
    color: "rgb(var(--color-control-placeholder))",
    fontSize: "var(--text-sm)",
    lineHeight: "var(--text-sm--line-height)",
  },
  label: {
    alignItems: "center",
    color: "rgb(var(--color-control))",
    columnGap: 4,
    display: "inline-flex",
    fontSize: "var(--text-sm)",
    fontWeight: "var(--font-weight-medium)",
    lineHeight: "var(--text-sm--line-height)",
  },
  error: {
    color: "rgb(var(--color-error))",
    fontSize: "var(--text-xs)",
    lineHeight: "var(--text-xs--line-height)",
  },
  section: {
    paddingBlock: 24,
    rowGap: 16,
    "@media (min-width: 1024px)": {
      display: "flex",
      rowGap: 0,
    },
  },
  sectionContent: {
    flex: 1,
    marginTop: 16,
    "@media (min-width: 1024px)": {
      marginTop: 0,
      paddingInline: 16,
    },
  },
  sectionHeader: {
    display: "flex",
    flexDirection: "column",
    rowGap: 8,
    textAlign: "left",
    "@media (min-width: 1024px)": {
      width: "25%",
    },
  },
  sectionHeadingRow: {
    alignItems: "center",
    columnGap: 16,
    display: "flex",
    flexWrap: "wrap",
    justifyContent: "flex-start",
    rowGap: 8,
    width: "100%",
    "@media (min-width: 640px)": {
      flexWrap: "nowrap",
    },
  },
  sectionTitle: {
    color: "rgb(var(--color-main))",
    fontSize: "var(--text-2xl)",
    fontWeight: "var(--font-weight-semibold)",
    lineHeight: "var(--text-2xl--line-height)",
  },
  sectionDescription: {
    color: "rgb(var(--color-control-light))",
    fontSize: "var(--text-sm)",
    lineHeight: "var(--text-sm--line-height)",
  },
  singleColumnSection: {
    display: "flex",
    flexDirection: "column",
    paddingBlock: 24,
    rowGap: 16,
  },
  singleColumnHeader: {
    display: "flex",
    flexDirection: "column",
    rowGap: 8,
    width: "100%",
  },
  singleColumnContent: {
    display: "flex",
    flexDirection: "column",
    minWidth: 0,
    rowGap: 16,
  },
});

export function formFieldStyle() {
  return formStyles.field;
}

export function formFieldSectionGapStyle() {
  return formStyles.fieldSectionGap;
}

export function formFieldHorizontalStyle() {
  return formStyles.fieldHorizontal;
}

export function formFieldControlStyle() {
  return formStyles.fieldControl;
}

export function formLabelStyle() {
  return formStyles.label;
}

export function formErrorStyle() {
  return formStyles.error;
}

export function formControlGroupStyle() {
  return formStyles.controlGroup;
}

export function formControlRowStyle() {
  return formStyles.controlRow;
}

export function formFieldGroupStyle(
  density: "default" | "compact" = "default"
) {
  return [
    formStyles.fieldGroup,
    density === "compact" && formStyles.fieldGroupCompact,
  ];
}

export function formFieldHeaderStyle() {
  return formStyles.fieldHeader;
}

export function formFieldTitleStyle() {
  return formStyles.fieldTitle;
}

export function formFieldDescriptionStyle() {
  return formStyles.fieldDescription;
}

export function formSectionStyle() {
  return formStyles.section;
}

const formSectionNoPaddingStyles = stylex.create({
  root: {
    paddingBlock: 0,
  },
});

export function formSectionNoPaddingStyle() {
  return formSectionNoPaddingStyles.root;
}

export function formSectionHeaderStyle() {
  return formStyles.sectionHeader;
}

export function formSectionHeadingRowStyle() {
  return formStyles.sectionHeadingRow;
}

export function formSectionTitleStyle() {
  return formStyles.sectionTitle;
}

export function formSectionContentStyle() {
  return formStyles.sectionContent;
}

export function formSectionDescriptionStyle() {
  return formStyles.sectionDescription;
}

export function singleColumnFormSectionStyle() {
  return formStyles.singleColumnSection;
}

export function singleColumnFormHeaderStyle() {
  return formStyles.singleColumnHeader;
}

export function singleColumnFormContentStyle() {
  return formStyles.singleColumnContent;
}

const stickyActionFooterStyles = stylex.create({
  root: {
    width: "100%",
  },
  content: {
    alignItems: "center",
    display: "flex",
    flexWrap: "wrap",
    justifyContent: "space-between",
  },
  side: {
    alignItems: "center",
    display: "flex",
  },
  right: {
    columnGap: 8,
    marginInlineStart: "auto",
  },
});

export function stickyActionFooterStyle() {
  return stickyActionFooterStyles.root;
}

export function stickyActionFooterContentStyle() {
  return stickyActionFooterStyles.content;
}

export function stickyActionFooterSideStyle() {
  return stickyActionFooterStyles.side;
}

export function stickyActionFooterRightStyle() {
  return stickyActionFooterStyles.right;
}

export const overlaySurfaceClassName = [
  "max-h-60",
  "overflow-y-auto",
  "overflow-x-hidden",
  "rounded-sm",
  "border",
  "border-control-border",
  "bg-background",
  "py-1",
  "shadow-md",
  "focus:outline-hidden",
].join(" ");

const rowBaseStyles = stylex.create({
  base: {
    alignItems: "center",
    color: "rgb(var(--color-control))",
    cursor: "pointer",
    display: "flex",
    lineHeight: "var(--text-sm--line-height)",
    minWidth: 0,
    position: "relative",
    textAlign: "start",
    transitionDuration: "150ms",
    transitionProperty:
      "color, background-color, border-color, text-decoration-color, fill, stroke",
    transitionTimingFunction: "cubic-bezier(0.4, 0, 0.2, 1)",
    userSelect: "none",
    width: "100%",
    ":disabled": {
      cursor: "not-allowed",
      opacity: 0.5,
    },
    ":focus": {
      backgroundColor: "rgb(var(--color-control-bg))",
      outlineStyle: "none",
    },
    ":hover": {
      backgroundColor: "rgb(var(--color-control-bg))",
    },
  },
});

export const menuRowStateClassName = [
  "data-highlighted:bg-control-bg",
  "data-selected:bg-accent/5",
  "aria-selected:bg-accent/5",
  "disabled:pointer-events-none",
  "disabled:opacity-50",
  "aria-disabled:pointer-events-none",
  "aria-disabled:opacity-50",
  "data-disabled:pointer-events-none",
  "data-disabled:opacity-50",
].join(" ");

export const listRowStateClassName = [
  "hover:bg-control-bg",
  "data-selected:bg-accent/5",
  "aria-selected:bg-accent/5",
  "disabled:pointer-events-none",
  "disabled:opacity-50",
  "aria-disabled:pointer-events-none",
  "aria-disabled:opacity-50",
  "data-disabled:pointer-events-none",
  "data-disabled:opacity-50",
].join(" ");

const rowSizeStyles = stylex.create({
  sm: {
    columnGap: 8,
    fontSize: "var(--text-sm)",
    minHeight: 32,
    paddingBlock: 6,
    paddingInline: 8,
  },
  md: {
    columnGap: 8,
    fontSize: "var(--text-sm)",
    minHeight: 36,
    paddingBlock: 8,
    paddingInline: 12,
  },
});

export type RowSize = keyof typeof rowSizeStyles;

export function menuRowStyle(size: RowSize = "sm") {
  return [rowBaseStyles.base, rowSizeStyles[size]];
}

const denseFormStyles = stylex.create({
  section: {
    display: "flex",
    flexDirection: "column",
    rowGap: 16,
    paddingBlock: 16,
  },
  header: {
    display: "flex",
    flexDirection: "column",
    rowGap: 8,
    width: "100%",
  },
  headingRowHorizontal: {
    alignItems: "center",
    columnGap: 16,
    display: "grid",
    gridTemplateColumns: "224px minmax(0, 1fr)",
    rowGap: 8,
    width: "100%",
  },
  content: { minWidth: 0 },
});
export function denseFormSectionStyle() {
  return denseFormStyles.section;
}
export function denseFormHeaderStyle() {
  return denseFormStyles.header;
}
export function denseFormHeadingRowHorizontalStyle() {
  return denseFormStyles.headingRowHorizontal;
}
export function denseFormContentStyle() {
  return denseFormStyles.content;
}
export function denseFormTitleStyle() {
  return formStyles.fieldTitle;
}
