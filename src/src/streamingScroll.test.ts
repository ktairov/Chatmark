// @vitest-environment jsdom
import { expect, it } from "vitest";
import { scrollStreamingContentIntoView } from "./streamingScroll";

it("keeps the live end visible as reasoning and footer height grow", () => {
  const container=document.createElement("div");
  let height=1200;
  Object.defineProperty(container,"scrollHeight",{get:()=>height});
  container.scrollTop=100;
  for(const growth of [0,30,0,15,0,50]){
    height+=growth;
    scrollStreamingContentIntoView(container,false);
    expect(container.scrollTop).toBe(height);
  }
});

it("does not alternate between the top and bottom of an oversized compact preview", () => {
  const container=document.createElement("div");
  const preview=document.createElement("article");
  preview.dataset.messageId="compact-stream";
  container.append(preview);
  container.scrollTop=400;
  let height=800;
  container.getBoundingClientRect=()=>({top:0,bottom:400} as DOMRect);
  preview.getBoundingClientRect=()=>({top:500-container.scrollTop,bottom:500+height-container.scrollTop} as DOMRect);
  scrollStreamingContentIntoView(container,true);
  expect(container.scrollTop).toBe(916);
  for(let index=0;index<4;index++){
    scrollStreamingContentIntoView(container,true);
    expect(container.scrollTop).toBe(916);
  }
  height+=100;
  scrollStreamingContentIntoView(container,true);
  expect(container.scrollTop).toBe(1016);
  scrollStreamingContentIntoView(container,true);
  expect(container.scrollTop).toBe(1016);
});

it("keeps a small compact preview visible above the viewport", () => {
  const container=document.createElement("div");
  const preview=document.createElement("article");
  preview.dataset.messageId="compact-stream";
  container.append(preview);
  container.scrollTop=300;
  container.getBoundingClientRect=()=>({top:0,bottom:400} as DOMRect);
  preview.getBoundingClientRect=()=>({top:-50,bottom:100} as DOMRect);
  scrollStreamingContentIntoView(container,true);
  expect(container.scrollTop).toBe(234);
});

it("does not move the scroll position when no compact preview is mounted", () => {
  const container=document.createElement("div");
  container.scrollTop=300;
  scrollStreamingContentIntoView(container,true);
  expect(container.scrollTop).toBe(300);
});
