// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from "vitest";
import { readWorkspaceState, writeWorkspaceState } from "./workspaceState";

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
});
