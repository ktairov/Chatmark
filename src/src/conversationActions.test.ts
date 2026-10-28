import { beforeEach, expect, it, vi } from "vitest";
import { api } from "./api";
import { appendOutgoingMessage, queueConversationChange, saveStoredConversation } from "./conversationActions";
import { conversationFixture, deferred } from "./test/fixtures";

vi.mock("./api", () => ({
  api: { create: vi.fn(), save: vi.fn(), append: vi.fn(), attachImage: vi.fn() },
}));

beforeEach(() => vi.resetAllMocks());

it("materializes a draft only once when two saves overlap", async () => {
  const draft = conversationFixture("draft-1", "Draft");
  const created = conversationFixture("stored-1", "Draft");
  const pending = deferred<typeof created>();
  vi.mocked(api.create).mockReturnValue(pending.promise);
  vi.mocked(api.save).mockImplementation(async value => ({...value,updated_at:"2026-10-28T09:00:00Z"}));
  const inFlight = new Map<string, Promise<typeof draft>>();
  const first = saveStoredConversation(draft, draft.id, inFlight);
  const second = saveStoredConversation({ ...draft, title: "Updated draft" }, draft.id, inFlight);
  pending.resolve(created);
  const [firstSaved, secondSaved] = await Promise.all([first, second]);
  expect(api.create).toHaveBeenCalledOnce();
  expect(firstSaved.id).toBe(created.id);
  expect(secondSaved).toMatchObject({ id: created.id, title: "Updated draft" });
  expect(vi.mocked(api.save).mock.calls[1][0].updated_at).toBe(firstSaved.updated_at);
  expect(inFlight.size).toBe(0);
});

it("serializes changes against the last saved revision without losing either change", async () => {
  const source=conversationFixture("chat");
  const pending=deferred<typeof source>();
  const inFlight=new Map<string,Promise<typeof source|null>>();
  vi.mocked(api.save).mockReturnValueOnce(pending.promise).mockImplementationOnce(async value=>value);
  const first=queueConversationChange(inFlight,"workspace/chat",source,chat=>({...chat,context:{...chat.context,skill_ids:["architect"]}}),()=>true);
  const second=queueConversationChange(inFlight,"workspace/chat",source,chat=>({...chat,context:{...chat.context,skill_ids:[...chat.context.skill_ids!,"reviewer"]}}),()=>true);
  expect(api.save).toHaveBeenCalledOnce();
  pending.resolve({...source,updated_at:"2026-10-28T09:00:00Z",context:{...source.context,skill_ids:["architect"]}});
  await first;
  const saved=await second;
  expect(vi.mocked(api.save).mock.calls[1][0].updated_at).toBe("2026-10-28T09:00:00Z");
  expect(saved?.context.skill_ids).toEqual(["architect","reviewer"]);
  expect(inFlight.size).toBe(0);
});

it("cancels queued changes after navigation and propagates real save conflicts", async () => {
  for(const fails of [false,true]){
    vi.mocked(api.save).mockReset();
    const source=conversationFixture("chat");
    const pending=deferred<typeof source>();
    const inFlight=new Map<string,Promise<typeof source|null>>();
    vi.mocked(api.save).mockReturnValue(pending.promise);
    let current=true;
    const first=queueConversationChange(inFlight,"workspace/chat",source,chat=>chat,()=>current);
    const second=queueConversationChange(inFlight,"workspace/chat",source,chat=>chat,()=>current);
    const results=Promise.allSettled([first,second]);
    current=false;
    if(fails)pending.reject("Conversation changed on disk");else pending.resolve(source);
    const settled=await results;
    expect(api.save).toHaveBeenCalledOnce();
    if(fails)expect(settled).toEqual([{status:"rejected",reason:"Conversation changed on disk"},{status:"rejected",reason:"Conversation changed on disk"}]);
    else expect(settled[1]).toEqual({status:"fulfilled",value:null});
    expect(inFlight.size).toBe(0);
  }
});

it("does not append an outgoing message after its conversation is invalidated", async () => {
  const chat = conversationFixture("first", "First conversation");
  const image = { id: "pending", name: "image.png", mimeType: "image/png", data: "Zm9v" };
  const pending = deferred<Awaited<ReturnType<typeof api.attachImage>>>();
  vi.mocked(api.attachImage).mockReturnValue(pending.promise);
  let current = true;
  const onAppended = vi.fn();
  const send = appendOutgoingMessage(chat, { text: "Question", attachments: [], images: [image], skillIds: [] }, () => current, onAppended);
  current = false;
  pending.resolve({ id: "saved-image", name: "image.png", kind: "image", path: ".chatmark/assets/first/image.png", copied: true });
  expect(await send).toBeNull();
  expect(api.append).not.toHaveBeenCalled();
  expect(onAppended).not.toHaveBeenCalled();
});
