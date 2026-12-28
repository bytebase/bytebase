import { RadioGroupItem } from "@/components/ui/radio-group";
import { SQLEditorThemeScope } from "@/modules/sql-editor/components/theme/SQLEditorThemeScope";
import type { SQLEditorTheme } from "@/modules/sql-editor/components/theme/types";

// The keyword and number colors of Visual Studio Dark and Light. A thumbnail
// approximates every syntax theme with one of them so that it needs no editor.
const SYNTAX = {
  dark: { keyword: "#569cd6", number: "#b5cea8" },
  light: { keyword: "#0000ff", number: "#098658" },
};

interface ThemeCardProps {
  value: string;
  title: string;
  theme: SQLEditorTheme;
  syntax: keyof typeof SYNTAX;
}

export function ThemeCard({
  value,
  title,
  theme,
  syntax,
}: Readonly<ThemeCardProps>) {
  const { keyword, number } = SYNTAX[syntax];
  return (
    <RadioGroupItem
      card
      value={value}
      aria-label={title}
      contentClassName="flex-1"
    >
      <span>{title}</span>
      <div aria-hidden className="-ml-6 mt-2">
        <SQLEditorThemeScope
          theme={theme}
          className="overflow-hidden rounded-xs border border-block-border bg-background text-main"
        >
          <div className="flex h-4 border-b border-block-border">
            <div className="w-12 border-r border-t-[3px] border-r-block-border border-t-accent" />
          </div>
          <pre className="overflow-hidden px-2 py-1.5 font-mono text-xs">
            <span style={{ color: keyword }}>SELECT</span> id, name
            {"\n"}
            <span style={{ color: keyword }}>FROM</span> users
            {"\n"}
            <span style={{ color: keyword }}>LIMIT</span>{" "}
            <span style={{ color: number }}>50</span>;
          </pre>
        </SQLEditorThemeScope>
      </div>
    </RadioGroupItem>
  );
}
