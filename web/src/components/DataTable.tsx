import type { ReactNode } from "react";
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
  const inset = framed
    ? "[&_td:first-child]:pl-4 [&_td:last-child]:pr-4 [&_th:first-child]:pl-4 [&_th:last-child]:pr-4"
    : "[&_td:first-child]:pl-5 [&_td:last-child]:pr-5 [&_th:first-child]:pl-5 [&_th:last-child]:pr-5";
  const table = (
    <Table className={cn(inset, "[&_td]:py-3", minWidth)}>
      <TableCaption className="sr-only">{caption}</TableCaption>
      <TableHeader className="bg-muted/40">
        <TableRow className="hover:bg-transparent">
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
      <TableBody>{children}</TableBody>
    </Table>
  );
  return framed ? <div className="min-w-0 overflow-hidden rounded-lg border">{table}</div> : table;
}
