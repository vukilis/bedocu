// A QR code drawn by the server (internal/qrsvg) shown as an image: no
// frontend QR library, and an <img> can't run anything the SVG holds.
// Cold routes use it: no icons or primitives here.
import { cn } from "@/lib/utils";

/** The data: URL of an SVG document (CSP img-src allows data:). */
export function svgDataUrl(svg: string): string {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

export function QrImage({ svg, alt, className }: { svg: string; alt: string; className?: string }) {
  return (
    <div className={cn("rounded-lg border bg-white p-3 shadow-sm", className)}>
      <img
        src={svgDataUrl(svg)}
        alt={alt}
        width={200}
        height={200}
        draggable={false}
        className="block size-[200px] [image-rendering:pixelated]"
      />
    </div>
  );
}
