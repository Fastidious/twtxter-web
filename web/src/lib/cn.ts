import { type ClassValue, clsx } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// Our type scale and corners (app.css --text-*, --radius-*): without them,
// tailwind-merge takes text-small for a color and drops the text color it's
// merged with, and keeps a component's corners beside the ones that replace them.
const twMerge = extendTailwindMerge({
  extend: {
    theme: { radius: ["mark", "item", "card", "pop", "sheet"] },
    classGroups: { "font-size": [{ text: ["meta", "small", "twt", "read", "lead", "title", "display"] }] },
  },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
