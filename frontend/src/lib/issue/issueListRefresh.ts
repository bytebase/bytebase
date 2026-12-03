// Global "refresh the issue list" signal.
const listeners = new Set<() => void>();

export const refreshIssueList = (): void => {
  for (const listener of listeners) {
    listener();
  }
};
