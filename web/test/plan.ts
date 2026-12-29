import { act } from "react";
import { click, settle, typeInto } from "./render";

export async function openPlan(container: Element, label?: string) {
  const button = Array.from(container.querySelectorAll("button")).find((node) => !label || node.textContent === label);
  if (!button) throw new Error("Missing trigger " + label);
  await click(button);
  const form = document.querySelector("form");
  if (!form) throw new Error("Missing plan form");
  return form;
}

export async function enter(form: HTMLFormElement, name: string, value: string) {
  const input = form.elements.namedItem(name);
  if (!(input instanceof HTMLInputElement)) throw new Error("Missing input " + name);
  await typeInto(input, value);
}

export async function select(form: HTMLFormElement, name: string, value: string) {
  const input = form.elements.namedItem(name);
  if (!(input instanceof HTMLSelectElement)) throw new Error("Missing select " + name);
  await act(async () => {
    input.value = value;
    if (input.value !== value) throw new Error("Missing option on " + name);
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await settle();
}

export async function closePlan(form: HTMLFormElement) {
  await click(Array.from(form.querySelectorAll("button[type=button]")).find((b) => ["닫기", "Close"].includes(b.textContent ?? ""))!);
}
