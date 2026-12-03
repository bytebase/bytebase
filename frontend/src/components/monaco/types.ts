import type * as monaco from "monaco-editor";

export type MonacoModule = typeof monaco;

export type IStandaloneCodeEditor = monaco.editor.IStandaloneCodeEditor;
export type IStandaloneEditorConstructionOptions =
  monaco.editor.IStandaloneEditorConstructionOptions;
export type IStandaloneDiffEditor = monaco.editor.IStandaloneDiffEditor;
export type IStandaloneDiffEditorConstructionOptions =
  monaco.editor.IStandaloneDiffEditorConstructionOptions;

export type ITextModel = monaco.editor.ITextModel;
export type Selection = monaco.Selection;

export type AdviceOption = {
  severity: "ERROR" | "WARNING";
  message: string;
  source?: string;
  startLineNumber: number;
  startColumn: number;
  endLineNumber: number;
  endColumn: number;
};

export type LineHighlightOption = {
  startLineNumber: number;
  endLineNumber: number;
  options: monaco.editor.IModelDecorationOptions;
};

export type AutoCompleteContextScene = "query" | "all";

export type AutoCompleteContext = {
  instance: string;
  database?: string;
  schema?: string;
  scene?: AutoCompleteContextScene;
};
