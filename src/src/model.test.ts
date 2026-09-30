import { describe, expect, it } from "vitest";
import { buildConversationTree, estimatedTokens, visibleMessages, type Conversation, type ConversationMeta } from "./model";

const meta=(id:string,parent:string|null=null):ConversationMeta=>({chatmark_version:1,id,title:id,created_at:"2026-01-01",updated_at:"2026-01-01",archived:false,encrypted:false,parent_conversation_id:parent,forked_from_message_id:null,default_provider:null,default_model:null,thinking_mode:"off",tags:[],pinned:false,attachment_count:0});

describe("conversation model",()=>{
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
});
