import { expect, it } from "vitest";
import { bindingError, bindingFromEvent, effectiveBinding, matchesBinding } from "./keybindings";

it("validates conflicts against effective defaults, disabled entries and reserved keys",()=>{
  expect(bindingError({})).toBeNull();
  expect(effectiveBinding("chatmark.search")).toBe("CmdOrCtrl+K");
  expect(bindingError({"chatmark.new-conversation":"CmdOrCtrl+K"})).toContain("Search conversations");
  expect(bindingError({"chatmark.new-conversation":"CmdOrCtrl+K","chatmark.search":""})).toBeNull();
  expect(bindingError({"chatmark.search":"CmdOrCtrl+C"})).toContain("reserved");
  for(const value of ["A","CmdOrCtrl+Escape","CmdOrCtrl+F01","CmdOrCtrl+Shift+Alt+K"])expect(bindingError({"chatmark.search":value})).not.toBeNull();
  expect(bindingError({unknown:""})).not.toBeNull();
  expect(bindingError({"chatmark.composer.submit":"Shift+Enter","chatmark.composer.newline":"Enter"})).toBeNull();
  expect(bindingError({"chatmark.search":"Enter"})).not.toBeNull();
  expect(bindingError({"chatmark.composer.newline":"Enter"})).toContain("conflict");
});

it("records physical letter keys and matches the configured composer action without matching IME input",()=>{
  const event={key:"\u0444",code:"KeyA",ctrlKey:true,metaKey:false,altKey:true,shiftKey:false,isComposing:false};
  expect(bindingFromEvent(event)).toBe("CmdOrCtrl+Alt+A");
  const overrides={"chatmark.composer.submit":"CmdOrCtrl+Alt+A"};
  expect(matchesBinding(event,"chatmark.composer.submit",overrides)).toBe(true);
  expect(matchesBinding({...event,isComposing:true},"chatmark.composer.submit",overrides)).toBe(false);
  expect(matchesBinding(event,"chatmark.composer.submit",{"chatmark.composer.submit":""})).toBe(false);
  expect(bindingFromEvent({...event,ctrlKey:false})).toBeNull();
});

it("offers one configurable day/night toggle instead of directional theme shortcuts",()=>{
  expect(effectiveBinding("chatmark.theme.toggle")).toBe("CmdOrCtrl+D");
  expect(matchesBinding({key:"d",code:"KeyD",metaKey:true,ctrlKey:false,altKey:false,shiftKey:false,isComposing:false},"chatmark.theme.toggle")).toBe(true);
  expect(bindingError({"chatmark.theme.toggle":"CmdOrCtrl+Shift+L"})).toBeNull();
  expect(bindingError({"chatmark.theme.day":"CmdOrCtrl+Shift+L"})).toBe("Unknown shortcut action.");
  expect(bindingError({"chatmark.theme.night":"CmdOrCtrl+Shift+L"})).toBe("Unknown shortcut action.");
});
