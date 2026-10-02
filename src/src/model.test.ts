import { describe, expect, it } from "vitest";
import { buildConversationTree, createConversationDraft, draftHasChanges, estimatedTokens, folderMoveDestination, visibleMessages, withEditedMessage, type Conversation, type ConversationMeta } from "./model";
import { settingsFixture } from "./test/fixtures";

const meta=(id:string,parent:string|null=null):ConversationMeta=>({chatmark_version:1,id,title:id,created_at:"2026-01-01",updated_at:"2026-01-01",archived:false,encrypted:false,parent_conversation_id:parent,forked_from_message_id:null,default_provider:null,default_model:null,thinking_mode:"off",tags:[],pinned:false,folder:"",attachment_count:0});

describe("conversation model",()=>{
  it("creates an unsaved draft with inherited model and detects meaningful edits",()=>{
    const draft=createConversationDraft(settingsFixture,"Projects",["Work"]);
    expect(draft.id).toMatch(/^draft-/);
    expect(draft.messages).toEqual([]);
    expect(draft.default_model).toBe("old-model");
    expect(draftHasChanges(draft,{...draft})).toBe(false);
    expect(draftHasChanges(draft,{...draft,title:"A named chat"})).toBe(true);
  });
  it("builds independent branch trees",()=>{
    const tree=buildConversationTree([meta("child","root"),meta("root"),meta("other")]);
    expect(tree.map(item=>item.id)).toEqual(["root","other"]);
    expect(tree[0].children[0].id).toBe("child");
  });
  it("excludes deleted and explicitly excluded messages from context",()=>{
    const conversation={...meta("chat"),system_prompt:"System",context:{include_system_prompt:true,include_summaries:true,excluded_message_ids:["two"]},messages:[
      {id:"one",role:"user" as const,content:"one",created_at:"",attachments:[],state:"active" as const,interrupted:false,source_message_ids:[]},
      {id:"two",role:"assistant" as const,content:"two",created_at:"",attachments:[],state:"active" as const,interrupted:false,source_message_ids:[]},
      {id:"three",role:"user" as const,content:"three",created_at:"",attachments:[],state:"deleted" as const,interrupted:false,source_message_ids:[]},
    ]} satisfies Conversation;
    expect(visibleMessages(conversation).map(item=>item.id)).toEqual(["one"]);
    expect(estimatedTokens(conversation)).toBe(Math.ceil("Systemone".length/4));
  });
  it("edits a message and marks later history as inconsistent",()=>{
    const conversation={...meta("chat"),system_prompt:"",context:{include_system_prompt:true,include_summaries:true,excluded_message_ids:[]},messages:[
      {id:"one",role:"user" as const,content:"before",created_at:"",attachments:[],state:"active" as const,interrupted:false,source_message_ids:[]},
      {id:"two",role:"assistant" as const,content:"reply",created_at:"",attachments:[],state:"active" as const,interrupted:false,source_message_ids:[]},
    ]} satisfies Conversation;
    const edited=withEditedMessage(conversation,"one","after","2026-01-02");
    expect(edited?.messages[0].content).toBe("after");
    expect(edited?.messages[1].inconsistent).toBe(true);
    expect(withEditedMessage(conversation,"missing","after","2026-01-02")).toBeNull();
  });
  it("allows folders to move to a sibling or Chats, but not into themselves",()=>{
    expect(folderMoveDestination("projects/notes","archive")).toBe("archive/notes");
    expect(folderMoveDestination("projects/notes","")).toBe("notes");
    expect(folderMoveDestination("projects/notes","projects")).toBeNull();
    expect(folderMoveDestination("projects","projects/notes")).toBeNull();
    expect(folderMoveDestination("projects","projects")).toBeNull();
  });
});
