export const isDescendantOf = (
  node: Element | null | undefined,
  selector: string
) => {
  while (node) {
    if (node.matches(selector)) {
      return true;
    }
    node = node.parentElement;
  }
  return false;
};

export const findAncestor = (
  node: HTMLElement | SVGElement | null | undefined,
  selector: string
) => {
  while (node) {
    if (node.matches(selector)) {
      return node;
    }
    node = node.parentElement;
  }
  return undefined;
};
