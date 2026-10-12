// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, it, vi } from "vitest";
import { api } from "../api";
import { appMenuState } from "../appMenu";
import { deferred, settingsFixture } from "../test/fixtures";
import { useNativeMenu } from "./useNativeMenu";

vi.mock("../api",()=>({api:{updateMenu:vi.fn()}}));

it("serializes pending updates and skips obsolete menu snapshots",async()=>{
  Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
  const pending=deferred<void>();
  const first=appMenuState({settings:settingsFixture,conversation:null,locked:null,task:undefined,busy:false,conversationRunning:false,workspaceRunning:false,sidebarOpen:true,contextOpen:false,systemOpen:false,tasksView:false});
  const second={...first,items:{...first.items,"chatmark.toggle-sidebar":{enabled:true,text:"Show Sidebar"}}};
  const third={...first,recent_workspaces:["/latest"]};
  vi.mocked(api.updateMenu).mockReturnValueOnce(pending.promise).mockResolvedValue();
  const onError=vi.fn();
  const host=document.createElement("div");
  const root=createRoot(host);
  function Harness({state}:{state:typeof first}){useNativeMenu(state,onError);return null}
  try{
    await act(async()=>root.render(<Harness state={first}/>));
    await act(async()=>root.render(<Harness state={second}/>));
    await act(async()=>root.render(<Harness state={third}/>));
    expect(api.updateMenu).toHaveBeenCalledTimes(1);
    await act(async()=>pending.resolve());
    expect(api.updateMenu).toHaveBeenCalledTimes(2);
    expect(api.updateMenu).toHaveBeenLastCalledWith(third);
    expect(onError).not.toHaveBeenCalled();
  }finally{await act(async()=>root.unmount())}
});
