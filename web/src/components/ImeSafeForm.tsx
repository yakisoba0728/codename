import type { FormHTMLAttributes, KeyboardEvent } from "react";

/**
 * A form whose Enter key does not submit while an IME composition is open:
 * the Enter that confirms a Korean syllable must not send a half-typed value
 * (final/05 §10). Use it for every form instead of <form>.
 */
export function ImeSafeForm({ onKeyDown, ...rest }: FormHTMLAttributes<HTMLFormElement>) {
  const guard = (event: KeyboardEvent<HTMLFormElement>) => {
    // keyCode 229 covers browsers that end composition before keydown.
    if (event.key === "Enter" && (event.nativeEvent.isComposing || event.keyCode === 229)) {
      event.preventDefault();
      return;
    }
    onKeyDown?.(event);
  };
  return <form {...rest} onKeyDown={guard} />;
}
