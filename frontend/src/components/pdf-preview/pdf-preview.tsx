"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";

interface PDFPreviewProps {
  url: string | null;
  refreshKey?: number;
  baselinePages?: number | null;
}

export function PDFPreview({ url, refreshKey = 0, baselinePages }: PDFPreviewProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [pageNum, setPageNum] = useState(1);
  const [numPages, setNumPages] = useState(0);
  const [scale, setScale] = useState(1.15);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!url) {
      setNumPages(0);
      setError(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);

    (async () => {
      try {
        const pdfjs = await import("pdfjs-dist");
        pdfjs.GlobalWorkerOptions.workerSrc = `https://unpkg.com/pdfjs-dist@${pdfjs.version}/build/pdf.worker.min.mjs`;

        const sep = url.includes("?") ? "&" : "?";
        const res = await fetch(`${url}${sep}t=${refreshKey}`, {
          credentials: "include",
          cache: "no-store",
        });
        if (!res.ok) {
          throw new Error(res.status === 404 ? "PDF not compiled yet." : `Failed to load PDF (${res.status}).`);
        }
        const buf = await res.arrayBuffer();
        const doc = await pdfjs.getDocument({ data: buf }).promise;
        if (cancelled) return;
        setNumPages(doc.numPages);
        const target = Math.min(pageNum, doc.numPages) || 1;
        if (target !== pageNum) setPageNum(target);

        const page = await doc.getPage(target);
        const viewport = page.getViewport({ scale });
        const canvas = canvasRef.current;
        if (!canvas || cancelled) return;
        const ctx = canvas.getContext("2d");
        if (!ctx) return;
        canvas.height = viewport.height;
        canvas.width = viewport.width;
        await page.render({ canvas, canvasContext: ctx, viewport }).promise;
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : "Failed to render PDF.");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [url, refreshKey, pageNum, scale]);

  const overflow =
    typeof baselinePages === "number" && baselinePages > 0 && numPages > baselinePages;

  return (
    <div className="flex flex-col rounded-md border border-border bg-neutral-100">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-white px-3 py-2">
        <div className="flex items-center gap-1.5">
          <Button
            size="sm"
            variant="outline"
            disabled={pageNum <= 1}
            onClick={() => setPageNum((p) => Math.max(1, p - 1))}
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </Button>
          <span className="min-w-[72px] text-center text-xs text-muted-foreground">
            {numPages > 0 ? `Page ${pageNum} / ${numPages}` : "No PDF"}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={pageNum >= numPages}
            onClick={() => setPageNum((p) => Math.min(numPages, p + 1))}
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </Button>
        </div>

        <div className="flex items-center gap-1.5">
          {overflow && (
            <Badge variant="warning">
              Overflow: {baselinePages} → {numPages} pages
            </Badge>
          )}
          <Button size="sm" variant="outline" onClick={() => setScale((s) => Math.max(0.6, s - 0.15))}>
            <ZoomOut className="h-3.5 w-3.5" />
          </Button>
          <span className="w-10 text-center text-xs">{Math.round(scale * 100)}%</span>
          <Button size="sm" variant="outline" onClick={() => setScale((s) => Math.min(2.2, s + 0.15))}>
            <ZoomIn className="h-3.5 w-3.5" />
          </Button>
        </div>
      </div>

      <div className="flex min-h-[520px] items-start justify-center overflow-auto p-4">
        {loading && <p className="py-12 text-sm text-muted-foreground">Rendering PDF preview…</p>}
        {!loading && error && <p className="py-12 text-sm text-muted-foreground">{error}</p>}
        {!loading && !error && !url && (
          <p className="py-12 text-sm text-muted-foreground">Compile to view PDF preview.</p>
        )}
        <canvas
          ref={canvasRef}
          className={error || !url ? "hidden" : "rounded border border-border bg-white shadow-sm"}
        />
      </div>
    </div>
  );
}
