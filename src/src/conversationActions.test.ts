import { beforeEach, expect, it, vi } from "vitest";
import { api } from "./api";
import { appendOutgoingMessage, saveStoredConversation } from "./conversationActions";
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
  vi.mocked(api.save).mockImplementation(async value => value);
  const inFlight = new Map<string, Promise<typeof draft>>();
  const first = saveStoredConversation(draft, draft.id, inFlight);
  const second = saveStoredConversation({ ...draft, title: "Updated draft" }, draft.id, inFlight);
  pending.resolve(created);
  const [firstSaved, secondSaved] = await Promise.all([first, second]);
  expect(api.create).toHaveBeenCalledOnce();
  expect(firstSaved.id).toBe(created.id);
  expect(secondSaved).toMatchObject({ id: created.id, title: "Updated draft" });
  expect(inFlight.size).toBe(0);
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
