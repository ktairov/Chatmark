import { expect, it } from "vitest";
import { undoMessageChange } from "./conversationUndo";
import { conversationFixture } from "./test/fixtures";
import { withEditedMessage } from "./model";

it("undoes only changed message fields while preserving later messages and metadata",()=>{
  const before=conversationFixture("chat");
  const after={...before,messages:before.messages.map(message=>({...message,state:"deleted" as const}))};
  const current={...after,title:"Renamed later",updated_at:"2026-10-29T12:00:00Z",tags:["later"],messages:[...after.messages,{...before.messages[0],id:"later",content:"New message"}]};
  const restored=undoMessageChange(current,before,after)!;
  expect(restored).toMatchObject({title:current.title,updated_at:current.updated_at,tags:["later"]});
  expect(restored.messages).toEqual([before.messages[0],current.messages[1]]);
});

it("refuses to overwrite a subsequent edit or restore a missing affected message",()=>{
  const before=conversationFixture("chat");
  const after=withEditedMessage(before,before.messages[0].id,"Edited","2026-10-29T12:00:00Z")!;
  expect(undoMessageChange({...after,messages:[{...after.messages[0],content:"Edited again"}]},before,after)).toBeNull();
  expect(undoMessageChange({...after,messages:[]},before,after)).toBeNull();
  expect(undoMessageChange({...after,id:"other"},before,after)).toBeNull();
});

it("restores summary history and downstream consistency flags after an edit",()=>{
  const before=conversationFixture("chat");
  before.messages[0].role="summary";
  before.messages.push({...before.messages[0],id:"answer",role:"assistant",content:"Later answer"});
  const after=withEditedMessage(before,before.messages[0].id,"Edited summary","2026-10-29T12:00:00Z")!;
  expect(after.messages[0].summary_edits).toHaveLength(1);
  expect(after.messages[1].inconsistent).toBe(true);
  expect(undoMessageChange(after,before,after)?.messages).toEqual(before.messages);
});
