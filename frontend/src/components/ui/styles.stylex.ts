import * as stylex from "@stylexjs/stylex";

export const typography = {
  overlayTitle: "text-lg font-semibold",
  groupLabel: "text-xs font-medium",
  resultValue: "font-mono text-compact font-normal",
} as const;

export const navigationStyles = {
  row: "flex min-h-11 md:min-h-7.5 w-full shrink-0 items-center gap-2 rounded-xs px-2 py-1 text-left text-sm leading-5 font-normal text-control hover:bg-link-hover hover:text-main focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-indicator cursor-pointer",
  bar: "flex min-h-13 shrink-0 items-center md:min-h-11",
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
    fontSize: "var(--text-xs)",
    lineHeight: "var(--text-xs--line-height)",
    gap: 6,
    iconSize: 14,
  },
  sm: {
    height: 28,
    minHeight: 28,
    paddingInline: 8,
    paddingBlock: 6,
    fontSize: "var(--text-xs)",
    lineHeight: "var(--text-xs--line-height)",
    gap: 6,
    iconSize: 16,
  },
  md: {
    height: 32,
    minHeight: 32,
    paddingInline: 12,
    paddingBlock: 6,
    fontSize: "var(--text-compact)",
    lineHeight: "var(--text-compact--line-height)",
    gap: 6,
    iconSize: 16,
  },
  lg: {
    height: 40,
    minHeight: 40,
    paddingInline: 16,
    paddingBlock: 8,
    fontSize: "var(--text-sm)",
    lineHeight: "var(--text-sm--line-height)",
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
  xs: { width: controlSize.xs.height },
  sm: { width: controlSize.sm.height },
  md: { width: controlSize.md.height },
  lg: { width: controlSize.lg.height },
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
    height: controlSize.xs.height,
  },
  sm: {
    height: controlSize.sm.height,
  },
  md: {
    height: controlSize.md.height,
  },
  lg: {
    height: controlSize.lg.height,
  },
});

const controlMinHeightStyles = stylex.create({
  xs: {
    minHeight: controlSize.xs.minHeight,
  },
  sm: {
    minHeight: controlSize.sm.minHeight,
  },
  md: {
    minHeight: controlSize.md.minHeight,
  },
  lg: {
    minHeight: controlSize.lg.minHeight,
  },
});

const controlPaddingInlineStyles = stylex.create({
  xs: {
    paddingInline: controlSize.xs.paddingInline,
  },
  sm: {
    paddingInline: controlSize.sm.paddingInline,
  },
  md: {
    paddingInline: controlSize.md.paddingInline,
  },
  lg: {
    paddingInline: controlSize.lg.paddingInline,
  },
});

const controlTextStyles = stylex.create({
  xs: {
    fontSize: controlSize.xs.fontSize,
    lineHeight: controlSize.xs.lineHeight,
  },
  sm: {
    fontSize: controlSize.sm.fontSize,
    lineHeight: controlSize.sm.lineHeight,
  },
  md: {
    fontSize: controlSize.md.fontSize,
    lineHeight: controlSize.md.lineHeight,
  },
  lg: {
    fontSize: controlSize.lg.fontSize,
    lineHeight: controlSize.lg.lineHeight,
  },
});

const controlGapStyles = stylex.create({
  xs: {
    columnGap: controlSize.xs.gap,
  },
  sm: {
    columnGap: controlSize.sm.gap,
  },
  md: {
    columnGap: controlSize.md.gap,
  },
  lg: {
    columnGap: controlSize.lg.gap,
  },
});

const controlMultilinePaddingStyles = stylex.create({
  xs: {
    paddingBlock: controlSize.xs.paddingBlock,
    paddingInline: controlSize.xs.paddingInline,
  },
  sm: {
    paddingBlock: controlSize.sm.paddingBlock,
    paddingInline: controlSize.sm.paddingInline,
  },
  md: {
    paddingBlock: controlSize.md.paddingBlock,
    paddingInline: controlSize.md.paddingInline,
  },
  lg: {
    paddingBlock: controlSize.lg.paddingBlock,
    paddingInline: controlSize.lg.paddingInline,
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

// The recessed track adds 4px vertical padding (`p-0.5`), so each segment
// subtracts 4px to keep the outer control height on the canonical size tier.
export const segmentTrackPaddingY = 4;

const segmentStyles = stylex.create({
  xs: { minHeight: controlSize.xs.minHeight - segmentTrackPaddingY },
  sm: { minHeight: controlSize.sm.minHeight - segmentTrackPaddingY },
  md: { minHeight: controlSize.md.minHeight - segmentTrackPaddingY },
  lg: { minHeight: controlSize.lg.minHeight - segmentTrackPaddingY },
});

export function segmentStyle(size: ControlSize) {
  return [
    segmentStyles[size],
    controlPaddingInlineStyles[size],
    controlTextStyles[size],
  ];
}

export function controlMultilineSizeStyle(size: ControlSize) {
  return [controlMultilinePaddingStyles[size], controlTextStyles[size]];
}

export function controlTriggerStyle(size: ControlSize, multiple: boolean) {
  return multiple
    ? controlMinHeightStyle(size, { gap: true })
    : controlSizeStyle(size, { gap: true });
}

export function controlTextStyle(size: ControlSize) {
  return controlTextStyles[size];
}

export const pageStyles = stylex.create({
  padding: {
    paddingInline: "var(--page-inset)",
  },
  paddedSections: {
    paddingBlock: 0,
    rowGap: 0,
  },
  toolbar: {
    alignItems: "center",
    columnGap: 8,
    display: "flex",
    flexWrap: "wrap",
    rowGap: 8,
  },
});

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
    rowGap: 8,
    width: "100%",
  },
  field: {
    display: "flex",
    flexDirection: "column",
    minWidth: 0,
    overflowWrap: "anywhere",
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
    minWidth: 0,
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

export const compactStepActionClassName =
  "touch-ui:hit-area max-md:col-start-2 max-md:justify-self-start max-md:h-auto max-md:min-h-7 max-md:max-w-full max-md:whitespace-normal max-md:wrap-anywhere";

export const popoverBoundsClassName =
  "max-w-[var(--available-width,calc(100vw-1rem))] max-h-[var(--available-height,calc(100dvh-1rem))] overflow-y-auto wrap-anywhere";

export const overlaySurfaceClassName = [
  "max-w-[var(--available-width,calc(100vw-1rem))] wrap-anywhere",
  "max-h-[min(15rem,var(--available-height,calc(100dvh-1rem)))]",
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
  "rounded-xs",
  "data-highlighted:bg-control-bg",
  "data-selected:bg-choice-bg",
  "aria-selected:bg-choice-bg",
  "disabled:pointer-events-none",
  "disabled:opacity-50",
  "aria-disabled:pointer-events-none",
  "aria-disabled:opacity-50",
  "data-disabled:pointer-events-none",
  "data-disabled:opacity-50",
].join(" ");

export const listRowStateClassName = [
  "hover:bg-control-bg",
  "data-selected:bg-choice-bg",
  "aria-selected:bg-choice-bg",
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
