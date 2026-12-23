import type * as monaco from "monaco-editor";
import type { Language } from "@/types";
import { MonacoEditor } from "./MonacoEditor";
import type {
  AdviceOption,
  IStandaloneEditorConstructionOptions,
  MonacoModule,
} from "./types";

export interface ReadonlyMonacoProps {
  advices?: AdviceOption[];
  autoHeight?: boolean;
  content: string;
  className?: string;
  language?: Language;
  max?: number;
  min?: number;
  options?: IStandaloneEditorConstructionOptions;
  onReady?: (
    monaco: MonacoModule,
    editor: monaco.editor.IStandaloneCodeEditor
  ) => void;
}

export function ReadonlyMonaco({
  advices = [],
  autoHeight = true,
  content,
  className = "",
  language = "sql",
  max = 600,
  min = 120,
  options,
  onReady,
}: ReadonlyMonacoProps) {
  return (
    <MonacoEditor
      advices={advices}
      autoHeight={autoHeight}
      className={className}
      content={content}
      language={language}
      max={max}
      min={min}
      options={options}
      onReady={onReady}
      readOnly
    />
  );
}

export default ReadonlyMonaco;
