// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from "vitest";
import { moveChatToolsPreference, readChatToolsEnabled, readChatWebToolsEnabled, readWorkspaceState, writeChatToolsEnabled, writeChatWebToolsEnabled, writeWorkspaceState } from "./workspaceState";

describe("workspace UI state",()=>{
  beforeEach(()=>localStorage.clear());
  it("keeps selection separate for each workspace",()=>{
    writeWorkspaceState("/notes/work",{activeId:"work-chat",folder:"Projects",archive:false});
    writeWorkspaceState("/notes/home",{activeId:"home-chat",folder:"",archive:true});
    expect(readWorkspaceState("/notes/work")).toEqual({activeId:"work-chat",folder:"Projects",archive:false});
    expect(readWorkspaceState("/notes/home")).toEqual({activeId:"home-chat",folder:"",archive:true});
  });
  it("ignores damaged state",()=>{
    localStorage.setItem("chatmark-workspace-state:%2Fnotes%2Fwork","not json");
    expect(readWorkspaceState("/notes/work")).toEqual({activeId:"",folder:"",archive:false});
  });
  it("keeps tool consent per workspace and chat until switched off",()=>{
    writeChatToolsEnabled("/notes/work","chat-a",true);
    writeChatWebToolsEnabled("/notes/work","chat-a",true);
    expect(readChatToolsEnabled("/notes/work","chat-a")).toBe(true);
    expect(readChatWebToolsEnabled("/notes/work","chat-a")).toBe(true);
    expect(readChatToolsEnabled("/notes/work","chat-b")).toBe(false);
    expect(readChatToolsEnabled("/notes/home","chat-a")).toBe(false);
    moveChatToolsPreference("/notes/work","chat-a","saved-chat");
    expect(readChatToolsEnabled("/notes/work","chat-a")).toBe(false);
    expect(readChatToolsEnabled("/notes/work","saved-chat")).toBe(true);
    expect(readChatWebToolsEnabled("/notes/work","saved-chat")).toBe(true);
    writeChatToolsEnabled("/notes/work","saved-chat",false);
    writeChatWebToolsEnabled("/notes/work","saved-chat",false);
    expect(readChatToolsEnabled("/notes/work","saved-chat")).toBe(false);
    expect(readChatWebToolsEnabled("/notes/work","saved-chat")).toBe(false);
  });
});
