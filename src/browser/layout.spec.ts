import { test, expect, type Locator } from "@playwright/test";
import russian from "../src/locales/ru.json";

async function box(locator: Locator) {
  await expect(locator).toBeVisible();
  return (await locator.boundingBox())!;
}
const center = (rect: { x: number; y: number; width: number; height: number }) => ({ x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 });
const near = (actual: number, expected: number) => expect(Math.abs(actual - expected)).toBeLessThanOrEqual(1);

test("missing workspace recovery keeps navigation accessible and fits the window",async({page})=>{
  await page.goto("/browser/fixture.html?view=workspace-missing");
  const recovery=page.getByRole("region",{name:"Workspace unavailable"});
  await expect(recovery.getByRole("heading",{name:"Workspace unavailable"})).toBeVisible();
  await expect(recovery.getByRole("button",{name:"Retry",exact:true})).toBeVisible();
  await expect(recovery.getByRole("button",{name:"Open Existing…",exact:true})).toBeVisible();
  await expect(recovery.getByRole("button",{name:"Settings",exact:true})).toBeVisible();
  expect(await recovery.evaluate(element=>element.scrollWidth>element.clientWidth)).toBe(false);
  await page.screenshot({path:`/tmp/chatmark-workspace-recovery-${test.info().project.name}.png`});
});

test("language settings switch immediately and translated controls fit the panel",async({page})=>{
  await page.goto("/browser/fixture.html?view=keybindings");
  await page.getByRole("button",{name:"Language",exact:true}).click();
  await page.getByRole("combobox",{name:"Interface language"}).selectOption("ru");
  await expect(page.locator("html")).toHaveAttribute("lang","ru");
  await expect(page.getByRole("button",{name:russian["Save settings"],exact:true})).toBeVisible();
  await expect(page.getByRole("button",{name:russian.General,exact:true})).toBeVisible();
  const overflow=await page.locator(".settings-body").evaluate(element=>element.scrollWidth>element.clientWidth);
  expect(overflow).toBe(false);
  await page.screenshot({path:`/tmp/chatmark-language-${test.info().project.name}.png`});
  await page.getByRole("combobox",{name:russian["Interface language"]}).selectOption("en");
  await expect(page.getByRole("button",{name:"Save settings",exact:true})).toBeVisible();
});

test("article card stays inside the message column and exports Markdown",async({page})=>{
  await page.goto("/browser/fixture.html?view=articles");
  const card=page.getByRole("region",{name:/Article: An article/});
  const cardBox=await box(card);
  const messageBox=await box(page.locator(".message-main"));
  expect(cardBox.x).toBeGreaterThanOrEqual(messageBox.x);
  expect(cardBox.x+cardBox.width).toBeLessThanOrEqual(messageBox.x+messageBox.width+1);
  const heading=await box(card.locator(".article-card-heading"));
  const actions=await box(card.locator(".article-card-actions"));
  near(center(actions).y,center(heading).y);
  near(center(await box(card.locator(":scope > svg"))).y,center(cardBox).y);
  near(center(await box(card.locator("strong"))).y,center(actions).y);
  near(actions.x+actions.width,heading.x+heading.width);
  await card.getByRole("button",{name:"Export",exact:true}).click();
  await expect(card.getByRole("status")).toHaveText("Exported to /exports/findings.md");
  await page.screenshot({path:`/tmp/chatmark-article-${test.info().project.name}.png`});
});

test("composer uses Command-Enter for a new line and Enter to send",async({page})=>{
  await page.goto("/browser/fixture.html?view=composerkeys");
  const input=page.getByPlaceholder("Message the model…");
  await input.fill("OneTwo");
  await input.evaluate(element=>(element as HTMLTextAreaElement).setSelectionRange(3,3));
  await input.press("Meta+Enter");
  await expect(input).toHaveValue("One\nTwo");
  expect(await page.evaluate(()=>(window as unknown as {composerSubmissions:string[]}).composerSubmissions)).toEqual([]);
  await input.press("Enter");
  await expect.poll(()=>page.evaluate(()=>(window as unknown as {composerSubmissions:string[]}).composerSubmissions)).toEqual(["One\nTwo"]);
});

test("keybinding controls fit the settings panel and record a shortcut",async({page})=>{
  await page.goto("/browser/fixture.html?view=keybindings");
  await page.getByRole("button",{name:"Keybindings",exact:true}).click();
  const record=page.getByRole("button",{name:"Change shortcut for New conversation",exact:true});
  const disable=page.getByRole("button",{name:"Disable shortcut for New conversation",exact:true});
  near(center(await box(record)).y,center(await box(disable)).y);
  await record.click();
  await expect(record).toBeFocused();
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("alert")).toContainText("Shortcut conflict");
  await expect(record).toBeFocused();
  await page.keyboard.press("Control+j");
  await expect(record).toContainText(/(?:⌘|Ctrl) J/);
  const overflow=await page.locator(".settings-body").evaluate(element=>element.scrollWidth>element.clientWidth);
  expect(overflow).toBe(false);
  await page.screenshot({path:`/tmp/chatmark-keybindings-${test.info().project.name}.png`});
});

test("composer follows the message column and shares its right gutter", async ({ page }) => {
  await page.goto("/browser/fixture.html");
  const message = await box(page.locator(".message-main"));
  const composer = await box(page.locator(".composer"));
  near(composer.x, message.x);
  near(composer.x + composer.width, message.x + message.width);
});

test("generating status and token speed stay vertically centered together", async ({ page }) => {
  await page.goto("/browser/fixture.html?view=activity");
  const activity = await box(page.getByRole("status"));
  const speed = await box(page.getByText("19.8 tok/s"));
  near(center(activity).y, center(speed).y);
  expect(activity.x + activity.width).toBeLessThanOrEqual(speed.x);
});

test("task icons do not shrink and schedule controls align in both modes", async ({ page }) => {
  await page.goto("/browser/fixture.html?view=tasks");
  // The modal covers the list, but its underlying layout must remain measurable.
  const icons = page.locator(".task-status-icon");
  const first = (await icons.nth(0).boundingBox())!;
  const second = (await icons.nth(1).boundingBox())!;
  near(first.width, second.width);
  near(first.height, second.height);
  expect(second.width).toBeGreaterThan(12);
  for (const mode of ["daily", "interval"]) {
    await page.getByRole("combobox", { name: "Repeat", exact: true }).selectOption(mode);
    const repeat = await box(page.locator(".task-calendar select"));
    const input = await box(page.locator(".task-calendar input"));
    near(repeat.height, input.height);
    near(repeat.y, input.y);
    near(repeat.width, input.width);
  }
});

test("account controls align and refreshing the catalog does not move search", async ({ page }) => {
  await page.goto("/browser/fixture.html?view=providers");
  await page.getByRole("button", { name: "Providers", exact: true }).click();
  const select = await box(page.locator(".provider-model-choice select"));
  const button = await box(page.getByRole("button", { name: "Test connection", exact: true }));
  near(select.height, button.height);
  near(select.y, button.y);
  for (const name of ["Check session", "Sign out"]) {
    const control = page.getByRole("button", { name, exact: true });
    const outer = center(await box(control));
    const inner = center(await box(control.locator("svg")));
    near(inner.x, outer.x); near(inner.y, outer.y);
  }
  const list = page.locator(".provider-model-list");
  const listBefore = await box(list);
  const panel = page.locator(".provider-details");
  await panel.evaluate(element => { element.scrollTop = 70; });
  const search = page.getByRole("textbox", { name: "Search models" });
  const before = await box(search);
  await page.getByRole("button", { name: "Refresh models" }).click();
  near((await box(search)).y, before.y);
  await page.evaluate(() => (window as unknown as {releaseCatalog:()=>void}).releaseCatalog());
  await expect(page.getByText("Model 79", {exact:true})).toBeAttached();
  near((await box(search)).y, before.y);
  near((await box(list)).height, listBefore.height);
  // A smaller refreshed catalog must not collapse the list and move its controls.
  await page.getByRole("button", { name: "Refresh models" }).click();
  await page.evaluate(() => (window as unknown as {releaseCatalog:(count:number)=>void}).releaseCatalog(3));
  await expect(page.getByText("Model 79", {exact:true})).not.toBeAttached();
  near((await box(search)).y, before.y);
  near((await box(list)).height, listBefore.height);
});
