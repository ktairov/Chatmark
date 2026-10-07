// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it, vi } from "vitest";
import { MarkdownContent } from "./MarkdownContent";

describe("code block copy button",()=>{
  it("copies only the code block text",async()=>{
    const writeText=vi.fn().mockResolvedValue(undefined);
    const originalClipboard=Object.getOwnPropertyDescriptor(navigator,"clipboard");
    Object.defineProperty(navigator,"clipboard",{configurable:true,value:{writeText}});
    const host=document.createElement("div");
    const root=createRoot(host);
    try{
      await act(async()=>root.render(<MarkdownContent>{"Before `inline`\n\n```js\nconst answer = 42;\n```"}</MarkdownContent>));
      await act(async()=>host.querySelector<HTMLButtonElement>('button[aria-label="Copy code"]')!.click());
      expect(writeText).toHaveBeenCalledWith("const answer = 42;\n");
      expect(host.querySelector<HTMLButtonElement>('button[aria-label="Copied code"]')).not.toBeNull();
    }finally{
      await act(async()=>root.unmount());
      if(originalClipboard)Object.defineProperty(navigator,"clipboard",originalClipboard);
      else Reflect.deleteProperty(navigator,"clipboard");
    }
  });
});
