import registry from "../keybindings.json";

export type Keybindings = Record<string, string>;
export const bindingActions = registry.actions;
const keys = new Set(["Enter", "Space", "Backspace", "Delete", "Home", "End", "PageUp", "PageDown", "Up", "Down", "Left", "Right", "Comma", "Period", "Slash", "Backslash", "Minus", "Equal", "Semicolon", "Quote", "Backquote", "BracketLeft", "BracketRight"]);
export const isComposerBinding = (id: string) => id === "chatmark.composer.submit" || id === "chatmark.composer.newline";

export function effectiveBinding(id: string, overrides: Keybindings = {}): string {
  return overrides[id] ?? bindingActions.find(action => action.id === id)?.shortcut ?? "";
}

export function bindingError(overrides: Keybindings): string | null {
  for (const [id, value] of Object.entries(overrides)) {
    if (!bindingActions.some(action => action.id === id)) return "Unknown shortcut action.";
    if (!value) continue;
    if (isComposerBinding(id) && ["Enter", "Shift+Enter"].includes(value)) continue;
    const parts = value.split("+");
    const key = parts.pop()!;
    const modifiers = parts.join("+");
    if (!["CmdOrCtrl", "CmdOrCtrl+Alt", "CmdOrCtrl+Shift", "CmdOrCtrl+Alt+Shift"].includes(modifiers)
      || !(keys.has(key) || /^[A-Z0-9]$/.test(key) || /^F([1-9]|1[0-9]|2[0-4])$/.test(key))) return "Use Cmd/Ctrl with a letter, number, function key or navigation key.";
  }
  const seen = new Map<string, string>();
  for (const action of bindingActions) {
    const value = effectiveBinding(action.id, overrides);
    if (!value) continue;
    if (registry.reserved.includes(value)) return "This shortcut is reserved for editing or window controls.";
    const previous = seen.get(value);
    if (previous) return `Shortcut conflict: ${previous} and ${action.label}. Disable or change one assignment first.`;
    seen.set(value, action.label);
  }
  return null;
}

type KeyEvent = Pick<KeyboardEvent, "key" | "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey" | "isComposing">;
export function bindingFromEvent(event: KeyEvent, allowEnter = false): string | null {
  if (event.isComposing || (event.metaKey && event.ctrlKey)) return null;
  let key = event.code.replace(/^(Key|Digit)/, "");
  if (!event.code) key = /^[a-z0-9]$/i.test(event.key) ? event.key.toUpperCase() : event.key;
  key = key.replace(/^Arrow/, "");
  if (key === "NumpadEnter") key = "Enter";
  if (key === ",") key = "Comma";
  if (key === " ") key = "Space";
  if (!event.metaKey && !event.ctrlKey) return allowEnter && key === "Enter" && !event.altKey ? (event.shiftKey ? "Shift+Enter" : "Enter") : null;
  if (!(keys.has(key) || /^[A-Z0-9]$/.test(key) || /^F([1-9]|1[0-9]|2[0-4])$/.test(key))) return null;
  return ["CmdOrCtrl", ...(event.altKey ? ["Alt"] : []), ...(event.shiftKey ? ["Shift"] : []), key].join("+");
}

export function matchesBinding(event: KeyEvent, id: string, overrides?: Keybindings): boolean {
  const value = effectiveBinding(id, overrides);
  return !!value && bindingFromEvent(event, isComposerBinding(id)) === value;
}

export function displayBinding(value: string): string {
  if (!value) return "Not assigned";
  const mac = typeof navigator !== "undefined" && /Mac/i.test(navigator.platform || navigator.userAgent);
  return value.split("+").map(part => ({CmdOrCtrl: mac ? "⌘" : "Ctrl", Alt: mac ? "⌥" : "Alt", Shift: mac ? "⇧" : "Shift", Comma: ",", Period: ".", Slash: "/", Backslash: "\\", Minus: "-", Equal: "=", Quote: "'", Semicolon: ";", Backquote: "`", BracketLeft: "[", BracketRight: "]"} as Record<string,string>)[part] || part).join(" ");
}
