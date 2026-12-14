import type { AnchorHTMLAttributes } from "react";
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
