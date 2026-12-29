import { useEffect, useState, type AnchorHTMLAttributes, type ReactNode } from "react";
import { href, type RouteRef } from "./routes";

type Props = Omit<AnchorHTMLAttributes<HTMLAnchorElement>, "href"> & { to: RouteRef };

/**
 * The only way to render an in-app link. Taking a RouteRef instead of a string
 * keeps every href a "#/…" route built from encoded parameters, so API values
 * can never become a javascript: or off-site URL.
 */
export function Link({ to, ...rest }: Props) {
  return <a {...rest} href={href(to)} />;
}

/** A local JSON attachment. Callers supply data, never a destination URL. */
export function JsonDownload({ data, name, children }: { data: object; name: string; children: ReactNode }) {
  const [link, setLink] = useState<{ data: object; url: string }>();
  useEffect(() => {
    const url = URL.createObjectURL(new Blob([JSON.stringify(data)], { type: "application/json" }));
    setLink({ data, url });
    return () => URL.revokeObjectURL(url);
  }, [data]);
  if (link?.data !== data || !/^[a-z0-9-]{1,80}$/.test(name)) return null;
  return <a className="text-sm font-medium underline underline-offset-4" download={name + ".json"} href={link.url}>{children}</a>;
}
