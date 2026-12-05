import { MaxImageAltRunes, MaxImagesPerTwt, MaxUploadBytes } from "@/api/types.gen";

export { MaxImagesPerTwt, MaxUploadBytes };

/** What the pod accepts for upload. */
export const IMAGE_TYPES = ["image/jpeg", "image/png", "image/gif", "image/webp"];

/**
 * Alt text as the pod writes it into ![alt](url): on one line, square
 * brackets turned to parentheses so the Markdown can't break, and capped.
 */
export function cleanAlt(alt: string): string {
  const s = alt.replace(/\s+/g, " ").trim().replaceAll("[", "(").replaceAll("]", ")");
  return [...s].slice(0, MaxImageAltRunes).join("");
}

/** The line the pod appends to a twt for each image. */
export function imageLine(alt: string, url: string): string {
  return `![${cleanAlt(alt)}](${url})`;
}

/** Why a file can't be attached, if it can't. */
export function rejectReason(file: File): string | undefined {
  if (!IMAGE_TYPES.includes(file.type)) return `${file.name || "That file"} isn't a JPEG, PNG, GIF or WebP image.`;
  if (file.size > MaxUploadBytes) {
    const MiB = 1 << 20;
    return `${file.name || "That image"} is ${(file.size / MiB).toFixed(1)} MB. Images can be up to ${MaxUploadBytes / MiB} MB.`;
  }
  return undefined;
}
