import { expect, it } from "vitest";
import { scheduledTaskInstruction } from "./scheduledTaskInstruction";
import { conversationFixture } from "./test/fixtures";

it("inherits one-off skills from the repeated user message after Send clears the composer",()=>{
  const chat=conversationFixture("first");chat.context.skill_ids=["permanent"];
  chat.messages[0].skill_ids=["research","permanent"];
  expect(scheduledTaskInstruction(chat,"",[])).toEqual({prompt:chat.messages[0].content,skill_ids:["permanent","research"],source_message_ids:[chat.messages[0].id]});
});
it("uses current skills for a new instruction without inheriting unrelated historical skills",()=>{
  const chat=conversationFixture("first");chat.context.skill_ids=["permanent"];chat.messages[0].skill_ids=["old-skill"];
  expect(scheduledTaskInstruction(chat,"  New daily instruction  ",["selected","permanent"])).toEqual({prompt:"New daily instruction",skill_ids:["permanent","selected"],source_message_ids:[chat.messages[0].id]});
});
it("ignores deleted user messages and assistant skills when choosing the repeated instruction",()=>{
  const chat=conversationFixture("first");chat.messages[0].skill_ids=["research"];
  chat.messages.push({...chat.messages[0],id:"deleted",state:"deleted",content:"Deleted question",skill_ids:["wrong"]});
  chat.messages.push({...chat.messages[0],id:"assistant",role:"assistant",content:"Assistant response",skill_ids:["wrong"]});
  chat.messages.push({...chat.messages[0],id:"previous-task-run",role:"assistant",task_id:"old-task",content:"Old report"});
  expect(scheduledTaskInstruction(chat," ",["next"])).toEqual({prompt:chat.messages[0].content,skill_ids:["next","research"],source_message_ids:[chat.messages[0].id,"assistant"]});
});

it("never selects local notes or disabled summaries as original task context",()=>{
  const chat=conversationFixture("first");
  chat.context.include_summaries=false;
  chat.messages.push({...chat.messages[0],id:"note",role:"note",content:"Private note"});
  chat.messages.push({...chat.messages[0],id:"summary",role:"summary",content:"Summary"});
  expect(scheduledTaskInstruction(chat,"Find updates",[]).source_message_ids).toEqual([chat.messages[0].id]);
  chat.context.include_summaries=true;
  expect(scheduledTaskInstruction(chat,"Find updates",[]).source_message_ids).toEqual([chat.messages[0].id,"summary"]);
});
