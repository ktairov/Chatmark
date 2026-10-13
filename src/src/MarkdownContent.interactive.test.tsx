// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it, vi } from "vitest";
import { openUrl } from "@tauri-apps/plugin-opener";
import { MarkdownContent } from "./MarkdownContent";
import { MarkdownNavigationProvider } from "./MarkdownNavigation";

vi.mock("@tauri-apps/plugin-opener",()=>({openUrl:vi.fn()}));

describe("code block copy button",()=>{
  it.each(["[Royal titles](History/royal_titles.md)","**Royal titles** (file `History/royal_titles.md`)"])("opens conversation references inside the app: %s",async text=>{
    const open=vi.fn().mockResolvedValue(undefined);const external=vi.mocked(openUrl).mockResolvedValue();external.mockClear();
    const host=document.createElement("div");const root=createRoot(host);
    try{
      await act(async()=>root.render(<MarkdownNavigationProvider open={open} onError={vi.fn()}><MarkdownContent>{text}</MarkdownContent></MarkdownNavigationProvider>));
      await act(async()=>host.querySelector("a")!.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true})));
      expect(open).toHaveBeenCalledWith({path:"History/royal_titles.md",messageId:null});expect(external).not.toHaveBeenCalled();
    }finally{await act(async()=>root.unmount());external.mockReset()}
  });
  it("opens stable conversation/message links and reports navigation failures",async()=>{
    const open=vi.fn().mockRejectedValue(new Error("Conversation not found"));const error=vi.fn();
    const host=document.createElement("div");const root=createRoot(host);
    try{
      const id="3076ac2d-1d24-483a-bd2c-095a5a9ea3ca";
      await act(async()=>root.render(<MarkdownNavigationProvider open={open} onError={error}><MarkdownContent>{`[Message](chatmark://conversation/${id}#message-one)`}</MarkdownContent></MarkdownNavigationProvider>));
      await act(async()=>host.querySelector("a")!.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true})));
      expect(open).toHaveBeenCalledWith({id,messageId:"message-one"});expect(error).toHaveBeenCalledWith(expect.objectContaining({message:"Conversation not found"}));
    }finally{await act(async()=>root.unmount())}
  });
  it("copies only the code block text",async()=>{
    const writeText=vi.fn().mockResolvedValue(undefined);
    const originalClipboard=Object.getOwnPropertyDescriptor(navigator,"clipboard");
    Object.defineProperty(navigator,"clipboard",{configurable:true,value:{writeText}});
    const host=document.createElement("div");
    const root=createRoot(host);
    try{
      await act(async()=>root.render(<MarkdownContent>{"Before `inline`\n\n```js\nconst answer = 42;\n```"}</MarkdownContent>));
      expect(host.querySelector("pre .hljs-keyword")).not.toBeNull();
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

it("preserves indentation and updates an unfinished highlighted Python block",async()=>{
  const host=document.createElement("div");
  const root=createRoot(host);
  try{
    await act(async()=>root.render(<MarkdownContent>{"```python\ndef greet():\n    return"}</MarkdownContent>));
    expect(host.querySelector("pre code")?.textContent).toBe("def greet():\n    return\n");
    await act(async()=>root.render(<MarkdownContent>{"```python\ndef greet():\n    return '<b>Hello</b>'\n```"}</MarkdownContent>));
    expect(host.querySelector("pre code")?.textContent).toBe("def greet():\n    return '<b>Hello</b>'\n");
    expect(host.querySelector("pre b")).toBeNull();
    expect(host.querySelector("pre .hljs-string")).not.toBeNull();
    const longCode=Array.from({length:500},(_,index)=>`value_${index} = ${index}  # generated value`).join("\n")+"\n";
    await act(async()=>root.render(<MarkdownContent>{`\`\`\`python\n${longCode}\`\`\``}</MarkdownContent>));
    expect(host.querySelector("pre code")?.textContent).toBe(longCode);
    expect(host.querySelectorAll("pre .hljs-comment")).toHaveLength(500);
  }finally{await act(async()=>root.unmount())}
});

describe("Markdown links",()=>{
  it("opens web links in the default browser without navigating the webview",async()=>{
    const open=vi.mocked(openUrl).mockResolvedValue(undefined);
    const host=document.createElement("div");
    const root=createRoot(host);
    try{
      await act(async()=>root.render(<MarkdownContent>{"[Example](https://example.com/page)"}</MarkdownContent>));
      const link=host.querySelector("a")!;
      const click=new MouseEvent("click",{bubbles:true,cancelable:true});
      await act(async()=>link.dispatchEvent(click));
      expect(click.defaultPrevented).toBe(true);
      expect(open).toHaveBeenCalledWith("https://example.com/page");
    }finally{
      await act(async()=>root.unmount());
      open.mockReset();
    }
  });

  it("reports opener errors and does not navigate inside Chatmark",async()=>{
    const open=vi.mocked(openUrl).mockRejectedValue(new Error("Could not open browser"));
    const onOpenLinkError=vi.fn();
    const host=document.createElement("div");
    const root=createRoot(host);
    try{
      await act(async()=>root.render(<MarkdownContent onOpenLinkError={onOpenLinkError}>{"[Example](https://example.com)"}</MarkdownContent>));
      const click=new MouseEvent("click",{bubbles:true,cancelable:true});
      await act(async()=>host.querySelector("a")!.dispatchEvent(click));
      expect(click.defaultPrevented).toBe(true);
      expect(onOpenLinkError).toHaveBeenCalledWith(expect.objectContaining({message:"Could not open browser"}));
    }finally{
      await act(async()=>root.unmount());
      open.mockReset();
    }
  });
});
