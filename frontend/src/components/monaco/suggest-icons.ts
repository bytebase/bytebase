import SchemaIconSVG from "lucide-static/icons/box.svg?raw";
import FunctionIconSVG from "lucide-static/icons/square-function.svg?raw";
import TableIconSVG from "lucide-static/icons/table.svg?raw";

const DatabaseIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" class="size-6">
  <path stroke-linecap="round" stroke-linejoin="round" d="M20.25 6.375c0 2.278-3.694 4.125-8.25 4.125S3.75 8.653 3.75 6.375m16.5 0c0-2.278-3.694-4.125-8.25-4.125S3.75 4.097 3.75 6.375m16.5 0v11.25c0 2.278-3.694 4.125-8.25 4.125s-8.25-1.847-8.25-4.125V6.375m16.5 0v3.75m-16.5-3.75v3.75m16.5 0v3.75C20.25 16.153 16.556 18 12 18s-8.25-1.847-8.25-4.125v-3.75m16.5 0c0 2.278-3.694 4.125-8.25 4.125s-8.25-1.847-8.25-4.125" />
</svg>`;

const ColumnIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="lucide lucide-columns-3">
  <rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/>
</svg>`;

const ViewBadgeSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke-linecap="round" stroke-linejoin="round">
  <g transform="scale(.75)" transform-origin="100% 100%" stroke="currentColor" stroke-width="3.5">
    <circle cx="6" cy="15" r="4"/>
    <circle cx="18" cy="15" r="4"/>
    <path d="M14 15a2 2 0 0 0-2-2 2 2 0 0 0-2 2m-7.5-2L5 7c.7-1.3 1.4-2 3-2m13.5 8L19 7c-.7-1.3-1.5-2-3-2"/>
  </g>
</svg>`;

const row = ".monaco-editor .suggest-widget .monaco-list .monaco-list-row";
const icon = ".suggest-icon.codicon.codicon-symbol-";
const view = `${icon}variable`;

const mask = (svg: string, color = "currentColor") => `
  content: " " !important;
  width: 16px;
  height: 16px;
  background-color: ${color};
  mask-image: url(data:image/svg+xml;base64,${btoa(svg)});
  mask-size: 100% 100%;`;

const STYLE_ID = "bb-react-monaco-suggest-icons";

// The stylesheet is shared by all editor instances. Resolve both view layers
// on the widget itself so even an open suggestion follows Monaco theme changes.
export const ensureSuggestOverrideStyle = () => {
  if (document.getElementById(STYLE_ID)) return;

  const style = document.createElement("style");
  style.id = STYLE_ID;
  style.textContent = `
${row} ${icon}module::before { ${mask(SchemaIconSVG)} }
${row} ${icon}class::before { ${mask(DatabaseIconSVG)} }
${row} ${icon}field::before { ${mask(TableIconSVG)} }
${row} ${icon}interface::before { ${mask(ColumnIconSVG)} }
${row} ${icon}function::before { ${mask(FunctionIconSVG)} }
${row} ${view} { position: relative; }
${row} ${view}::before {
  ${mask(TableIconSVG, "var(--vscode-editorSuggestWidget-foreground, rgb(var(--color-control-light)))")}
}
${row} ${view}::after {
  position: absolute;
  ${mask(ViewBadgeSVG, "var(--vscode-editorSuggestWidget-highlightForeground, rgb(var(--color-indicator)))")}
}
${row}.focused ${view}::before {
  background-color: var(--vscode-editorSuggestWidget-selectedForeground, currentColor);
}
${row}.focused ${view}::after {
  background-color: var(--vscode-editorSuggestWidget-focusHighlightForeground, currentColor);
}
.monaco-editor .suggest-widget.no-icons ${view}::after {
  display: none;
}`;
  document.head.appendChild(style);
};
