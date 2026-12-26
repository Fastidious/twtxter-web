/** What decides where a text box breaks its lines. */
const TYPE = [
  "fontFamily",
  "fontSize",
  "fontWeight",
  "fontStyle",
  "fontFeatureSettings",
  "fontVariationSettings",
  "fontKerning",
  "letterSpacing",
  "wordSpacing",
  "lineHeight",
  "tabSize",
  "textIndent",
  "paddingTop",
  "paddingRight",
  "paddingBottom",
  "paddingLeft",
] as const;

/**
 * The line of a text box that the character at index is on: its top and
 * bottom, in the window. Browsers tell where a caret is in a page's text but
 * not in a text box's, so this lays the same text out in a hidden copy.
 */
export function lineAt(el: HTMLTextAreaElement, index: number): { top: number; bottom: number } {
  const from = getComputedStyle(el);
  const copy = document.createElement("div");
  for (const p of TYPE) copy.style[p] = from[p];
  Object.assign(copy.style, {
    position: "fixed",
    top: "0",
    left: "0",
    visibility: "hidden",
    boxSizing: "border-box",
    width: `${el.clientWidth}px`,
    whiteSpace: "pre-wrap",
    overflowWrap: "break-word",
  });
  // What follows is laid out too, since a word wraps whole. A space of no
  // width stands for the end of the text, where a last empty line counts.
  const rest = document.createElement("span");
  rest.textContent = `${el.value.slice(index)}${String.fromCharCode(0x200b)}`;
  copy.append(el.value.slice(0, index), rest);
  document.body.append(copy);
  const line = rest.getClientRects()[0];
  const top = el.getBoundingClientRect().top - el.scrollTop;
  copy.remove();
  return { top: top + (line?.top ?? 0), bottom: top + (line?.bottom ?? 0) };
}
