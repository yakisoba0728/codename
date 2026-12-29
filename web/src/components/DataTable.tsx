import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { Table, TableBody, TableCaption, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { cn } from "@/lib/utils";

export interface Column {
  label: string;
  /** Numbers align right. */
  align?: "left" | "right";
  /** The header is read by screen readers only (a column of row links). */
  hidden?: boolean;
  className?: string;
}

interface Props {
  /** Read by screen readers; usually the section title. */
  caption: string;
  columns: readonly Column[];
  /**
   * The table sits inside a padded section body, so it gets a frame and a
   * smaller inset. Without it the table runs edge to edge in a flush section.
   */
  framed?: boolean;
  /** A minimum width (Tailwind class such as `min-w-[48rem]`); narrower screens scroll the table sideways. */
  minWidth?: string;
  children: ReactNode;
}

/**
 * A list as a table, the same on every screen: a caption, `th scope="col"`
 * headers on a muted bar, the first and last column inset to line up with
 * the section header, and rows of TableRow/TableCell. Column order follows
 * name → state → key facts → time → action.
 */
export function DataTable({ caption, columns, framed = false, minWidth, children }: Props) {
  const captionId = useId();
  const viewport = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLTableElement>(null);
  const [scrollable, setScrollable] = useState(false);

  // Both the available space (sidebar, zoom) and the data (more rows,
  // names resolving) can change without a window resize.
  useEffect(() => {
    const box = viewport.current;
    const table = content.current;
    if (!box || !table) return;
    const measure = () => setScrollable(box.scrollWidth > box.clientWidth || box.scrollHeight > box.clientHeight);
    measure();
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measure);
      return () => window.removeEventListener("resize", measure);
    }
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    observer.observe(table);
    return () => observer.disconnect();
  }, []);

  const inset = framed
    ? "[&_td:first-child]:pl-4 [&_td:last-child]:pr-4 [&_th:first-child]:pl-4 [&_th:last-child]:pr-4"
    : "[&_td:first-child]:pl-5 [&_td:last-child]:pr-5 [&_th:first-child]:pl-5 [&_th:last-child]:pr-5";
  return (
    <Table
      ref={content}
      containerProps={{
        ref: viewport,
        role: scrollable ? "region" : undefined,
        "aria-labelledby": scrollable ? captionId : undefined,
        tabIndex: scrollable ? 0 : undefined,
        className: cn("min-w-0 scroll-pt-12 scroll-px-2 overscroll-x-contain", framed && "rounded-lg border"),
      }}
      className={cn(inset, "[&_td]:py-3", minWidth)}
    >
      <TableCaption id={captionId} className="sr-only">
        {caption}
      </TableCaption>
      <TableHeader className="sticky top-0 z-1 bg-card shadow-[inset_0_-1px_0_var(--border)]">
        <TableRow className="bg-muted/40 hover:bg-muted/40">
          {columns.map((column, i) => (
            <TableHead
              key={i}
              scope="col"
              className={cn("text-muted-foreground", column.align === "right" && "text-right", column.className)}
            >
              {column.hidden ? <span className="sr-only">{column.label}</span> : column.label}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody className="[&_tr:focus-within]:bg-muted/60">{children}</TableBody>
    </Table>
  );
}
