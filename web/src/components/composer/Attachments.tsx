import { AlertCircle, RotateCw, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError, uploadImage } from "@/api/client";
import type { PostImage, Upload } from "@/api/types.gen";
import { imageLine, MaxImagesPerTwt, rejectReason } from "@/lib/attach";
import { cn } from "@/lib/cn";
import { IconButton } from "../ui/primitives";

export type Attachment = {
  key: string;
  /** What the thumbnail shows: the local file while it's here, else the upload. */
  preview: string;
  alt: string;
  status: "uploading" | "done" | "failed";
  progress: number;
  upload?: Upload;
  error?: string;
  file?: File;
};

type Saved = Pick<Attachment, "alt"> & { upload: Upload };

let seq = 0;

/**
 * The images on a draft: each uploads as soon as it's added, and the
 * finished ones are kept with the draft, so closing the composer loses none.
 */
export function useAttachments(draftKey: string | undefined) {
  const storeKey = draftKey && `${draftKey}.images`;
  const [items, setItems] = useState<Attachment[]>(() => {
    if (!storeKey) return [];
    try {
      const saved = JSON.parse(sessionStorage.getItem(storeKey) ?? "[]") as Saved[];
      return saved.map((s) => ({ key: `a${seq++}`, preview: s.upload.url, alt: s.alt, status: "done", progress: 1, upload: s.upload }));
    } catch {
      return [];
    }
  });
  const aborts = useRef(new Map<string, AbortController>());
  const objectURLs = useRef(new Set<string>());

  const patch = useCallback((key: string, p: Partial<Attachment>) => {
    setItems((xs) => xs.map((x) => (x.key === key ? { ...x, ...p } : x)));
  }, []);

  const start = useCallback(
    (key: string, file: File) => {
      const ctl = new AbortController();
      aborts.current.set(key, ctl);
      patch(key, { status: "uploading", progress: 0, error: undefined });
      uploadImage(file, (progress) => patch(key, { progress }), ctl.signal)
        .then((upload) => patch(key, { status: "done", progress: 1, upload }))
        .catch((e: unknown) => {
          if (e instanceof DOMException && e.name === "AbortError") return;
          const why = e instanceof ApiError ? e.problem.detail || e.problem.title : "Upload failed";
          patch(key, { status: "failed", error: why });
        })
        .finally(() => aborts.current.delete(key));
    },
    [patch],
  );

  const add = useCallback(
    (files: File[]) => {
      const room = MaxImagesPerTwt - items.length;
      const accepted: File[] = [];
      for (const f of files) {
        const why = rejectReason(f);
        if (why) toast.error(why);
        else accepted.push(f);
      }
      if (accepted.length > room) {
        toast.error(
          room > 0
            ? `A twt can carry ${MaxImagesPerTwt} images; ${accepted.length - room} left out.`
            : `A twt can carry ${MaxImagesPerTwt} images.`,
        );
      }
      const fresh = accepted.slice(0, Math.max(0, room)).map((file): Attachment => {
        const preview = URL.createObjectURL(file);
        objectURLs.current.add(preview);
        return { key: `a${seq++}`, preview, alt: "", status: "uploading", progress: 0, file };
      });
      if (!fresh.length) return;
      setItems((xs) => [...xs, ...fresh]);
      for (const a of fresh) start(a.key, a.file as File);
    },
    [items.length, start],
  );

  const remove = useCallback((key: string) => {
    aborts.current.get(key)?.abort();
    setItems((xs) => {
      const gone = xs.find((x) => x.key === key);
      if (gone && objectURLs.current.delete(gone.preview)) URL.revokeObjectURL(gone.preview);
      return xs.filter((x) => x.key !== key);
    });
  }, []);

  const retry = useCallback((a: Attachment) => a.file && start(a.key, a.file), [start]);
  const setAlt = useCallback((key: string, alt: string) => patch(key, { alt }), [patch]);

  // Keep the finished ones with the draft.
  useEffect(() => {
    if (!storeKey) return;
    const done: Saved[] = items.flatMap((a) => (a.upload ? [{ alt: a.alt, upload: a.upload }] : []));
    if (done.length) sessionStorage.setItem(storeKey, JSON.stringify(done));
    else sessionStorage.removeItem(storeKey);
  }, [items, storeKey]);

  // Leaving: stop uploads in flight and let go of the local previews.
  useEffect(() => {
    const ctls = aborts.current;
    const urls = objectURLs.current;
    return () => {
      for (const c of ctls.values()) c.abort();
      for (const u of urls) URL.revokeObjectURL(u);
    };
  }, []);

  const forget = useCallback(() => storeKey && sessionStorage.removeItem(storeKey), [storeKey]);

  const images: PostImage[] = items.flatMap((a) => (a.upload ? [{ uploadId: a.upload.id, alt: a.alt.trim() || undefined }] : []));
  // What the images add to the twt's length, as the pod will write them.
  const extraLength = items.reduce(
    (n, a) => n + 1 + [...imageLine(a.alt, a.upload?.url ?? `${location.origin}/media/${"x".repeat(24)}.jpg`)].length,
    0,
  );

  return {
    items,
    images,
    extraLength,
    full: items.length >= MaxImagesPerTwt,
    pending: items.some((a) => a.status === "uploading"),
    failed: items.some((a) => a.status === "failed"),
    add,
    remove,
    retry,
    setAlt,
    forget,
  };
}

/** The images attached to a draft, each with its description. */
export function AttachmentList({
  items,
  onAlt,
  onRemove,
  onRetry,
  onSend,
}: {
  items: Attachment[];
  onAlt: (key: string, alt: string) => void;
  onRemove: (key: string) => void;
  onRetry: (a: Attachment) => void;
  onSend: () => void;
}) {
  if (!items.length) return null;
  return (
    <ul className="mt-2 mb-1 space-y-2">
      {items.map((a, i) => (
        <li key={a.key} className="flex gap-3 rounded-[10px] border border-line bg-surface-2/40 p-2">
          <div className="relative size-16 shrink-0 overflow-hidden rounded-[7px] bg-surface-2">
            <img src={a.preview} alt="" className={cn("size-full object-cover transition-opacity", a.status !== "done" && "opacity-50")} />
            {a.status === "uploading" && (
              <div
                role="progressbar"
                aria-label={`Uploading image ${i + 1}`}
                aria-valuemin={0}
                aria-valuemax={100}
                aria-valuenow={Math.round(a.progress * 100)}
                className="absolute inset-x-1.5 bottom-1.5 h-1 overflow-hidden rounded-full bg-black/40"
              >
                <div
                  className={cn(
                    "h-full rounded-full bg-accent transition-[width]",
                    (a.progress === 0 || a.progress >= 1) && "animate-pulse",
                  )}
                  style={{ width: `${Math.max(6, a.progress * 100)}%` }}
                />
              </div>
            )}
            {a.status === "failed" && <AlertCircle className="absolute inset-0 m-auto size-6 text-error drop-shadow" strokeWidth={2} />}
          </div>
          <div className="min-w-0 flex-1">
            {a.status === "failed" ? (
              <div className="flex h-full flex-col items-start justify-center gap-1">
                <p className="text-small text-error">{a.error}</p>
                {a.file && (
                  <button
                    type="button"
                    onClick={() => onRetry(a)}
                    className="tap -ml-1.5 flex items-center gap-1.5 rounded-[5px] px-1.5 py-0.5 text-small font-medium text-muted hover:bg-surface hover:text-fg"
                  >
                    <RotateCw className="size-3.5" strokeWidth={2} />
                    Try again
                  </button>
                )}
              </div>
            ) : (
              <textarea
                value={a.alt}
                rows={2}
                maxLength={1000}
                onChange={(e) => onAlt(a.key, e.target.value.replace(/\n/g, " "))}
                onKeyDown={(e) => {
                  if (e.key !== "Enter") return;
                  e.preventDefault();
                  if (e.metaKey || e.ctrlKey) onSend();
                }}
                aria-label={`Description of image ${i + 1}`}
                placeholder="Describe it for people who can't see it"
                className="block h-16 w-full resize-none bg-transparent py-0.5 text-small leading-snug pointer-coarse:text-read text-fg outline-none placeholder:text-faint"
              />
            )}
          </div>
          <IconButton label={`Remove image ${i + 1}`} onClick={() => onRemove(a.key)} className="-mt-0.5 -mr-0.5">
            <X className="size-4" strokeWidth={2} />
          </IconButton>
        </li>
      ))}
    </ul>
  );
}

/** Image files in a paste or drop, unless it's text being pasted. */
export function imageFiles(data: DataTransfer | null, { textWins }: { textWins: boolean }): File[] {
  if (!data) return [];
  // Office apps put a picture of the copied text on the clipboard too.
  if (textWins && data.getData("text/plain").trim()) return [];
  return [...data.files].filter((f) => f.type.startsWith("image/"));
}

/** True while files are dragged anywhere over the window. */
export function useFileDrag(onDrop: (files: File[]) => void) {
  const [over, setOver] = useState(false);
  const depth = useRef(0);
  const drop = useRef(onDrop);
  drop.current = onDrop;
  useEffect(() => {
    const files = (e: DragEvent) => !!e.dataTransfer?.types.includes("Files");
    const enter = (e: DragEvent) => {
      if (!files(e)) return;
      e.preventDefault();
      depth.current++;
      setOver(true);
    };
    const overFn = (e: DragEvent) => {
      if (!files(e)) return;
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
    };
    const leave = (e: DragEvent) => {
      if (!files(e)) return;
      depth.current = Math.max(0, depth.current - 1);
      if (!depth.current) setOver(false);
    };
    // A drop anywhere attaches, rather than the browser opening the file
    // and losing the draft.
    const dropFn = (e: DragEvent) => {
      if (!files(e)) return;
      e.preventDefault();
      depth.current = 0;
      setOver(false);
      const got = [...(e.dataTransfer?.files ?? [])];
      if (got.length) drop.current(got);
    };
    window.addEventListener("dragenter", enter);
    window.addEventListener("dragover", overFn);
    window.addEventListener("dragleave", leave);
    window.addEventListener("drop", dropFn);
    return () => {
      window.removeEventListener("dragenter", enter);
      window.removeEventListener("dragover", overFn);
      window.removeEventListener("dragleave", leave);
      window.removeEventListener("drop", dropFn);
    };
  }, []);
  return over;
}
