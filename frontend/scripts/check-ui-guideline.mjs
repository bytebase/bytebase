// Enforces the objective subset of docs/agents/frontend-ux.md.
//
// This is a conservative static scanner, not a complete Tailwind evaluator.

import {
  readFileSync,
  readdirSync,
} from "node:fs";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import postcss from "postcss";
import ts from "typescript-6";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const frontendRoot = resolve(scriptDir, "..");
const sourceRoot = resolve(frontendRoot, "src");
const sharedPrimitivePrefix = "src/components/ui/";
const flatPrimitive = /\/(?:alert|badge|button|checkbox|input|number-input|sheet|switch|table|textarea|toast|tooltip|AgentTooltip)\.tsx$/;
const lifecycleStampPath =
  "src/routes/project/plan-detail/components/lifecycle/LifecycleStamp.tsx";
const issueLabelPath = "src/components/IssueLabel.tsx";
const largeFramePaths = new Set([
  "src/components/SelectionActionBar.tsx",
  "src/components/ui/dialog.tsx",
  "src/components/ui/alert-dialog.tsx",
  "src/modules/agent/components/ui/AgentDialog.tsx",
  "src/app/components/SessionExpiredSurface.tsx",
]);
const commentCardPaths = new Set([
  "src/routes/project/plan-detail/components/threads/CommentThreadCard.tsx",
  "src/routes/project/plan-detail/components/threads/statementThreads.css",
  "src/routes/project/plan-detail/components/threads/InlineThreadComposer.tsx",
  "src/routes/project/plan-detail/components/review/ReviewActivityTimeline.tsx",
]);
const isLargeRadius = (token, path) =>
  (largeFramePaths.has(path) && tailwindUtility(token) === "rounded-lg") ||
  (commentCardPaths.has(path) &&
    /^rounded(?:-[trblse]{1,2})?-lg$/.test(tailwindUtility(token) ?? ""));

const generatedPrefixes = ["src/types/proto-es/"];
const nativeControls = new Set(["button", "input", "select", "textarea"]);
const rawColorFamilies = [
  "slate",
  "gray",
  "zinc",
  "neutral",
  "stone",
  "red",
  "orange",
  "amber",
  "yellow",
  "lime",
  "green",
  "emerald",
  "teal",
  "cyan",
  "sky",
  "blue",
  "indigo",
  "violet",
  "purple",
  "fuchsia",
  "pink",
  "rose",
  "black",
  "white",
].join("|");
const rawColorProperties = [
  "accent",
  "bg",
  "border",
  "caret",
  "divide",
  "fill",
  "outline",
  "placeholder",
  "ring",
  "shadow",
  "stroke",
  "text",
].join("|");
const rawColorPattern = new RegExp(
  `(?:^|:)(?:${rawColorProperties})-(?:${rawColorFamilies})(?:-|/|$)`
);
const approvedGapValues = new Set(["0", "1", "1.5", "2", "3", "4", "6", "8"]);
const approvedRadiusValues = new Set(["none", "xs", "sm", "full"]);
const approvedCssRadiusValues = new Set([
  "0",
  "var(--radius-xs)",
  "var(--radius-sm)",
  "var(--radius-full)",
]);
const cssColorPropertyPattern = /^(?:color|[A-Za-z]+Color)$/;
const literalColorPattern = /#[\da-f]{3,8}\b|\b(?:rgb|rgba|hsl|hsla)\s*\(/gi;
const cssRadiusPropertyPattern = /^border(?:-[a-z]+)*-radius$/;
const inlineRadiusPropertyPattern = /^border(?:[A-Z][a-z]*)*Radius$/;
const dashedInlineRadiusPropertyPattern = /^border(?:-[a-z]+)*-radius$/;

const isGeneratedPath = (path) =>
  generatedPrefixes.some((prefix) => path.startsWith(prefix));

const isSharedPrimitive = (path) => path.startsWith(sharedPrimitivePrefix);

const sourceKind = (path) =>
  path.endsWith(".tsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS;

const createSourceFile = (source, path) =>
  ts.createSourceFile(path, source, ts.ScriptTarget.Latest, true, sourceKind(path));

const getTagName = (tagName) => {
  if (ts.isIdentifier(tagName)) return tagName.text;
  if (ts.isPropertyAccessExpression(tagName)) return tagName.name.text;
  return tagName.getText();
};

const staticStrings = (node) => {
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    return [node.text];
  }
  if (ts.isTemplateExpression(node)) {
    return [
      node.head.text,
      ...node.templateSpans.flatMap((span) => [
        ...staticStrings(span.expression),
        span.literal.text,
      ]),
    ];
  }
  if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    return [...staticStrings(node.left), ...staticStrings(node.right)];
  }
  if (ts.isCallExpression(node)) {
    return node.arguments.flatMap(staticStrings);
  }
  if (ts.isConditionalExpression(node)) {
    return [...staticStrings(node.whenTrue), ...staticStrings(node.whenFalse)];
  }
  if (ts.isParenthesizedExpression(node)) return staticStrings(node.expression);
  return [];
};

const classTokens = (value) => value.split(/\s+/).filter(Boolean);

const tailwindUtility = (token) => {
  let bracketDepth = 0;
  let utilityStart = 0;
  for (let index = 0; index < token.length; index++) {
    const character = token[index];
    if (character === "[") bracketDepth++;
    if (character === "]") bracketDepth--;
    if (character === ":" && bracketDepth === 0) utilityStart = index + 1;
  }
  return token.slice(utilityStart).replace(/^!|!$/g, "");
};

const attributeTokens = (node, attributeNames) => {
  const attribute = node.attributes.properties.find(
    (property) =>
      ts.isJsxAttribute(property) &&
      attributeNames.has(property.name.getText())
  );
  if (!attribute || !ts.isJsxAttribute(attribute) || !attribute.initializer) {
    return [];
  }

  const initializer = attribute.initializer;
  const values = ts.isJsxExpression(initializer) && initializer.expression
    ? staticStrings(initializer.expression)
    : staticStrings(initializer);
  return values.flatMap(classTokens);
};

const rulesForToken = (token) => {
  const rules = [];
  if (/(?:^|:)space-[xy]-/.test(token)) rules.push("no-space-between");
  if (rawColorPattern.test(token)) rules.push("no-raw-color");
  if (token.includes("dark:")) rules.push("no-manual-dark");
  if (/(?:^|:)(?:gap|gap-x|gap-y)-\[[^\]]+\]/.test(token)) {
    rules.push("no-arbitrary-gap");
  }
  const gapMatch = token.match(
    /(?:^|:)(?:gap|gap-x|gap-y)-(\d+(?:\.\d+)?)!?$/
  );
  if (gapMatch && !approvedGapValues.has(gapMatch[1])) {
    rules.push("no-off-scale-gap");
  }
  const utility = tailwindUtility(token);
  if (utility) {
    if (/^text-(?:xl|[3-9]xl)(?:\/.*)?$/.test(utility)) {
      rules.push("no-off-scale-type");
    }
    if (/^tracking-(?:tight|tighter|\[-.+\])$/.test(utility)) {
      rules.push("no-negative-tracking");
    }
    if (
      /(?:^|:)(?:sm|md|lg|xl|2xl):/.test(token) &&
      /^text-(?:xs|compact|sm|base|lg|2xl)(?:\/.*)?$/.test(utility)
    ) {
      rules.push("no-viewport-type");
    }
    const bareRadius = /^rounded(?:-[trblse]{1,2})?$/.test(utility);
    const radiusMatch = utility.match(
      /^rounded(?:-[trblse]{1,2})?-(\[[^\]]+\]|\([^)]+\)|[a-z0-9.]+)$/
    );
    if (
      bareRadius ||
      (radiusMatch && !approvedRadiusValues.has(radiusMatch[1]))
    ) {
      rules.push("no-off-scale-radius");
    }
  }
  if (/(?:^|:)(?:text|leading)-\[[^\]]+\]/.test(token)) {
    rules.push("no-arbitrary-type");
  }
  return rules;
};

const addViolation = (counts, path, rule, token) => {
  const key = JSON.stringify([path, rule, token]);
  const current = counts.get(key);
  counts.set(key, {
    path,
    rule,
    token,
    count: (current?.count ?? 0) + 1,
  });
};

const sortViolations = (violations) =>
  [...violations].sort(
    (a, b) =>
      a.path.localeCompare(b.path) ||
      a.rule.localeCompare(b.rule) ||
      a.token.localeCompare(b.token)
  );

export const isScannableSourcePath = (path) =>
  /\.(?:ts|tsx)$/.test(path) &&
  !path.endsWith(".d.ts") &&
  !/\.(?:test|spec)\.(?:ts|tsx)$/.test(path);

const isScannableCssPath = (path) => path.endsWith(".css");

const isScannablePath = (path) =>
  isScannableSourcePath(path) || isScannableCssPath(path);

const scanSheetWidth = (node, path, counts) => {
  if (getTagName(node.tagName) !== "SheetContent") return;
  for (const token of attributeTokens(node, new Set(["className"]))) {
    if (/(?:^|:)(?:w|min-w|max-w)-/.test(token)) {
      addViolation(counts, path, "no-ad-hoc-sheet-width", token);
    }
  }
};

const scanButtonDimensions = (node, path, counts, icons) => {
  if (isSharedPrimitive(path) || getTagName(node.tagName) !== "Button") return;
  for (const token of attributeTokens(node, new Set(["class", "className"]))) {
    const isDimensionOverride = /(?:^|:)(?:h|size)-/.test(token);
    const isIntrinsicHeight = token === "h-auto";
    const isResponsiveOverride =
      /^(?:sm|md|lg|xl|2xl|max-(?:sm|md|lg|xl|2xl)):(?:h|size)-/.test(
        token
      );
    if (isDimensionOverride && !isIntrinsicHeight && !isResponsiveOverride) {
      addViolation(counts, path, "no-button-dimension-override", token);
    }
  }
  if (!ts.isJsxOpeningElement(node)) return;
  const appearance = attributeTokens(node, new Set(["appearance"]));
  if (appearance.length && !appearance.includes("solid")) return;
  for (const child of node.parent.children) {
    if (!ts.isJsxSelfClosingElement(child) || !icons.has(getTagName(child.tagName))) continue;
    for (const token of attributeTokens(child, new Set(["className"]))) {
      if (/^m[lrsex]-/.test(tailwindUtility(token))) {
        addViolation(counts, path, "no-primary-icon-margin", token);
      }
    }
  }
};

const scanTextPill = (node, path, counts) => {
  const tagName = getTagName(node.tagName);
  if (tagName !== "Badge" && tagName !== "span") return;
  const tokens = attributeTokens(node, new Set(["className"])).map(
    tailwindUtility
  );
  if (
    path !== lifecycleStampPath &&
    path !== issueLabelPath &&
    tokens.includes("rounded-full") &&
    tokens.some((token) => /^(?:px|py)-/.test(token)) &&
    tokens.some((token) => /^text-(?:xs|compact|sm)$/.test(token)) &&
    (tagName === "Badge" ||
      tokens.some((token) => /^(?:bg|border)(?:-|$)/.test(token)))
  ) {
    addViolation(counts, path, "no-text-pill", "rounded-full");
  }
};

const alertTags = new Set(["Alert", "ProjectPageInfo", "WorkspacePageInfo", "NeonWarning"]);
const portaledSurfaces = new Set([
  "AgentPopoverContent",
  "AlertDialogContent",
  "DialogContent",
  "PopoverContent",
  "SheetContent",
]);
const operationSurfaces = new Set([
  ...portaledSurfaces,
  "ConfirmationPopover",
  "ProjectPageLayout",
  "WorkspacePageLayout",
]);

const scanAlertContract = (node, path, counts) => {
  if (isSharedPrimitive(path)) return;
  const name = getTagName(node.tagName);
  if (name === "AlertActions") {
    for (const token of attributeTokens(node, new Set(["className"]))) {
      if (/^(?:flex-row-reverse|flex-nowrap|justify-(?:end|center|between)|(?:mt|ml|pl)-.+)$/.test(tailwindUtility(token))) {
        addViolation(counts, path, "no-alert-action-layout-override", token);
      }
    }
  }
  if (name === "AlertActions" || name === "AlertRetryButton") {
    // A sibling action row is outside the frame even if it follows an alert.
    const element = ts.isJsxOpeningElement(node) ? node.parent : node;
    const parent = element.parent;
    if (ts.isJsxElement(parent) || ts.isJsxFragment(parent)) {
      const previous = parent.children.slice(0, parent.children.indexOf(element))
        .findLast((child) => !ts.isJsxText(child) || child.text.trim());
      const sibling = previous && (ts.isJsxElement(previous) ? previous.openingElement : previous);
      if (sibling && (ts.isJsxOpeningElement(sibling) || ts.isJsxSelfClosingElement(sibling)) &&
          alertTags.has(getTagName(sibling.tagName)) &&
          !attributeTokens(sibling, new Set(["appearance"])).includes("caption")) {
        addViolation(counts, path, "no-detached-alert-actions", name);
      }
    }
  }
  if (name === "FormError") {
    // Field validation can sit next to its input and be linked by aria-describedby.
    if (node.attributes.properties.some((p) => ts.isJsxAttribute(p) && p.name.getText() === "id")) return;
    const element = ts.isJsxOpeningElement(node) ? node.parent : node;
    for (let parent = element.parent; parent && !ts.isFunctionLike(parent); parent = parent.parent) {
      if (ts.isJsxAttribute(parent)) break;
      if (!ts.isJsxElement(parent)) continue;
      const surface = getTagName(parent.openingElement.tagName);
      if (surface === "div") continue;
      if (operationSurfaces.has(surface)) {
        addViolation(counts, path, "no-standalone-form-error", surface);
      }
      break;
    }
    return;
  }
  if (!alertTags.has(name)) return;

  const attributes = new Map();
  for (const property of node.attributes.properties) {
    if (!ts.isJsxAttribute(property)) continue;
    const value = property.initializer;
    attributes.set(property.name.getText(), value && ts.isJsxExpression(value) ? value.expression : value);
  }
  const appearance = attributes.get("appearance");
  const role = attributes.get("role");
  const announcesAlert = !role || (ts.isStringLiteralLike(role) && role.text === "alert");
  const caption = appearance && ts.isStringLiteralLike(appearance) && appearance.text === "caption";
  if (caption && attributes.has("actions")) {
    addViolation(counts, path, "no-caption-alert-actions", "actions");
  }
  if (attributes.get("showIcon")?.kind === ts.SyntaxKind.FalseKeyword) {
    addViolation(counts, path, "no-hidden-alert-icon", "showIcon");
  }
  for (let parent = node.parent; parent && !ts.isFunctionLike(parent); parent = parent.parent) {
    if (!ts.isJsxElement(parent)) continue;
    const tag = getTagName(parent.openingElement.tagName);
    // A popup renders outside the action row that owns its trigger.
    if (portaledSurfaces.has(tag)) break;
    if (tag === "AlertActions") {
      addViolation(counts, path, "no-alert-in-actions", "AlertActions");
      break;
    }
  }
  const scanCopy = (element) => {
    for (const token of attributeTokens(element, new Set(["className"]))) {
      if (token.includes("[&")) continue;
      const utility = tailwindUtility(token);
      if (/^(?:max-h|line-clamp)-(?!none$)/.test(utility)) {
        addViolation(counts, path, "no-alert-height-limit", token);
      }
      if (/^text-(?:info|warning|error)(?:[-/]|$)/.test(utility)) {
        addViolation(counts, path, "no-alert-color-override", token);
      }
    }
  };
  scanCopy(node);

  // Follow inline JSX through fragments and conditionals, not through props
  // owned by another component or the contents of a portal.
  const visitSlot = (child, actions = false) => {
    const visit = (item) => visitSlot(item, actions);
    if (!ts.isJsxElement(child) && !ts.isJsxSelfClosingElement(child)) {
      ts.forEachChild(child, visit);
      return;
    }
    const element = ts.isJsxElement(child) ? child.openingElement : child;
    const tag = getTagName(element.tagName);
    if (actions) {
      if (tag !== "AlertActions") addViolation(counts, path, "require-alert-actions", tag);
      return;
    }
    if (portaledSurfaces.has(tag)) return;
    const roles = attributeTokens(element, new Set(["role"]));
    if (alertTags.has(tag) || (announcesAlert && roles.includes("alert"))) {
      addViolation(counts, path, "no-nested-alert", tag);
      return;
    }
    if (tag === "AlertActions" || tag === "button" || tag.endsWith("Button") ||
        tag === "AgentPrimaryAction" || tag === "AgentPrimaryActionLink" || roles.includes("button")) {
      addViolation(counts, path, "no-alert-action-children", tag);
      return;
    }
    if (["p", "pre", "span", "div", "strong", "b", "em", "code", "ul", "ol", "li"].includes(tag)) scanCopy(element);
    if (ts.isJsxElement(child)) child.children.forEach(visit);
  };
  const actions = attributes.get("actions");
  if (actions && !caption) visitSlot(actions, true);
  for (const prop of ["title", "description"]) {
    const copy = attributes.get(prop);
    if (copy) visitSlot(copy);
  }
  if (ts.isJsxOpeningElement(node)) node.parent.children.forEach((child) => visitSlot(child));
};

const scanLiteralColor = (node, path, counts) => {
  if (!ts.isPropertyAssignment(node)) return;
  const propertyName = ts.isIdentifier(node.name) || ts.isStringLiteral(node.name)
    ? node.name.text
    : "";
  if (!cssColorPropertyPattern.test(propertyName)) return;

  const initializer = node.initializer;
  const values = ts.isStringLiteral(initializer) ||
      ts.isNoSubstitutionTemplateLiteral(initializer)
    ? [initializer.text]
    : [];
  for (const value of values) {
    if (value.includes("var(--")) continue;
    for (const match of value.matchAll(literalColorPattern)) {
      addViolation(counts, path, "no-literal-color", match[0]);
    }
  }
};

const propertyName = (node) =>
  ts.isIdentifier(node) || ts.isStringLiteral(node) ? node.text : "";

const scanInlineRadius = (node, path, counts) => {
  if (!ts.isPropertyAssignment(node) && !ts.isShorthandPropertyAssignment(node)) {
    return;
  }
  const name = propertyName(node.name);
  if (
    !inlineRadiusPropertyPattern.test(name) &&
    !dashedInlineRadiusPropertyPattern.test(name)
  ) {
    return;
  }
  addViolation(counts, path, "no-off-scale-radius", name);
};

export function scanSource(source, path) {
  if (isGeneratedPath(path)) return [];

  const sourceFile = createSourceFile(source, path);
  const icons = new Set();
  for (const statement of sourceFile.statements) {
    if (!ts.isImportDeclaration(statement) || statement.moduleSpecifier.text !== "lucide-react") continue;
    const bindings = statement.importClause?.namedBindings;
    if (bindings && ts.isNamedImports(bindings)) {
      for (const specifier of bindings.elements) icons.add(specifier.name.text);
    }
  }
  const counts = new Map();
  const mustBeFlat = flatPrimitive.test(path) &&
    (isSharedPrimitive(path) || path.startsWith("src/modules/agent/components/ui/"));
  const scanTokenValue = (value) => {
    const tokens = classTokens(value);
    if (
      tokens.includes("border-control-border") &&
      (tokens.includes("field-focus") || tokens.includes("field-group"))
    ) {
      addViolation(counts, path, "no-decorative-field-border", "border-control-border");
    }
    for (const token of tokens) {
      if (mustBeFlat && /^shadow(?:-(?:2?xs|sm|md|lg|2?xl|\[.+\]))?$/.test(tailwindUtility(token))) {
        addViolation(counts, path, "no-control-shadow", token);
      }
      for (const rule of rulesForToken(token)) {
        if (rule === "no-off-scale-radius" && isLargeRadius(token, path)) {
          continue;
        }
        addViolation(counts, path, rule, token);
      }
    }
  };
  const visit = (node) => {
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      scanTokenValue(node.text);
    }
    if (ts.isTemplateExpression(node)) {
      scanTokenValue(node.head.text);
      for (const span of node.templateSpans) scanTokenValue(span.literal.text);
    }

    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const tagName = getTagName(node.tagName);
      if (!isSharedPrimitive(path) && nativeControls.has(tagName)) {
        addViolation(counts, path, "no-native-control", tagName);
      }
      if (!isSharedPrimitive(path) && tagName === "table") {
        addViolation(counts, path, "no-raw-table", tagName);
      }
      scanSheetWidth(node, path, counts);
      scanButtonDimensions(node, path, counts, icons);
      scanTextPill(node, path, counts);
      scanAlertContract(node, path, counts);
    }
    scanLiteralColor(node, path, counts);
    scanInlineRadius(node, path, counts);
    ts.forEachChild(node, visit);
  };
  visit(sourceFile);
  return sortViolations(counts.values());
}

export function scanCssSource(source, path) {
  if (isGeneratedPath(path)) return [];

  const counts = new Map();
  const root = postcss.parse(source, { from: path });
  root.walkDecls((declaration) => {
    if (!cssRadiusPropertyPattern.test(declaration.prop)) return;
    const value = declaration.value.trim();
    if (commentCardPaths.has(path) && value === "var(--radius-lg)") return;
    if (!approvedCssRadiusValues.has(value)) {
      addViolation(
        counts,
        path,
        "no-off-scale-radius",
        `${declaration.prop}: ${value}`
      );
    }
  });
  root.walkAtRules("apply", (atRule) => {
    for (const token of classTokens(atRule.params)) {
      if (rulesForToken(token).includes("no-off-scale-radius")) {
        addViolation(counts, path, "no-off-scale-radius", token);
      }
    }
  });
  return sortViolations(counts.values());
}

const findSourceFiles = (directory) =>
  readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    const path = resolve(directory, entry.name);
    if (entry.isDirectory()) return findSourceFiles(path);
    if (!isScannablePath(path)) return [];
    return [path];
  });

const scanFrontend = () =>
  sortViolations(
    findSourceFiles(sourceRoot).flatMap((file) => {
      const path = relative(frontendRoot, file);
      const source = readFileSync(file, "utf8");
      return isScannableCssPath(path)
        ? scanCssSource(source, path)
        : scanSource(source, path);
    })
  );

const printViolation = (violation) => {
  const count = violation.count > 1 ? ` (${violation.count} occurrences)` : "";
  console.error(
    `- ${violation.path}: ${violation.rule}: ${violation.token}${count}`
  );
};

const run = () => {
  const reportOnly = process.argv.includes("--report-only");
  const violations = scanFrontend();

  if (reportOnly) {
    if (violations.length === 0) {
      console.log("No UI guideline violations found");
      return;
    }
    console.error(`Found ${violations.length} UI guideline fingerprints:\n`);
    violations.forEach(printViolation);
    return;
  }

  if (violations.length > 0) {
    console.error("UI guideline check failed:\n");
    violations.forEach(printViolation);
    process.exit(1);
  }

  console.log("UI guideline check passed");
};

if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) {
  run();
}
