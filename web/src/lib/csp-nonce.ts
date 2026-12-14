// The production CSP (ruling web-ui-v02 R-2, amended 2026-12-14) allows
// <style> elements only with the per-response nonce. Radix dialogs, sheets
// and menus lock page scroll through react-remove-scroll, which adds one
// <style> element through react-style-singleton; that library takes its
// nonce from get-nonce. Everything else styles through CSS files or CSSOM.
import { setNonce } from "get-nonce";

/**
 * Hands the nonce of the entry <script> to get-nonce and returns it. Browsers
 * hide the nonce attribute from getAttribute() once the CSP applies; the
 * `nonce` property keeps it. The development server sends no nonce, and then
 * nothing changes.
 */
export function adoptScriptNonce(doc: Document = document): string | undefined {
  const script = doc.querySelector<HTMLScriptElement>("script[nonce]");
  const nonce = script?.nonce || script?.getAttribute("nonce") || undefined;
  if (nonce) setNonce(nonce);
  return nonce;
}
