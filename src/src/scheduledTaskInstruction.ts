import type { ScheduledTask } from "./api";
import type { Conversation } from "./model";
import { visibleMessages } from "./model";

export function scheduledTaskInstruction(conversation:Conversation,draft:string,selectedSkills:string[]):Pick<ScheduledTask,"prompt"|"skill_ids"|"source_message_ids"> {
  const text=draft.trim();
  const previous=[...conversation.messages].reverse().find(message=>message.role==="user"&&message.state==="active");
  // Send clears one-off composer skills; repeating its question must retain that message's skills.
  const repeatedSkills=text?[]:previous?.skill_ids||[];
  return {
    prompt:text||previous?.content||"",
    skill_ids:[...new Set([...(conversation.context.skill_ids||[]),...selectedSkills,...repeatedSkills])],
    source_message_ids:visibleMessages(conversation).filter(message=>message.role!=="note"&&(conversation.context.include_summaries||message.role!=="summary")&&!message.task_id&&!message.run_id&&!message.id.startsWith("task-")).map(message=>message.id),
  };
}
