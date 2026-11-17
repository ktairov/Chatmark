import assert from "node:assert/strict";
import { test } from "vitest";
import { checkSignature, chooseSigningIdentity } from "./build-signing.mjs";

const development = "A".repeat(40), distribution = "B".repeat(40);
const available = `1) ${development} "Apple Development: Developer (ACCOUNT)"\n2) ${distribution} "Apple Distribution: Developer (TEAM)"`;

test("chooses a stable certificate and requires an explicit choice for ambiguous identities", () => {
  assert.equal(chooseSigningIdentity(available), development);
  assert.equal(chooseSigningIdentity(available, distribution.toLowerCase()), distribution);
  assert.throws(() => chooseSigningIdentity(available, "-"));
  assert.throws(() => chooseSigningIdentity("0 valid identities found"));
  const ambiguous = `${available}\n3) ${"C".repeat(40)} "Apple Development: Another (ACCOUNT)"`;
  assert.throws(() => chooseSigningIdentity(ambiguous));
});

test("rejects valid-looking ad-hoc or mismatched bundles", () => {
  const details = "Identifier=com.chatmark.desktop\nTeamIdentifier=TEAM\nAuthority=Apple Development: Developer";
  checkSignature(details, "com.chatmark.desktop");
  assert.throws(() => checkSignature(`${details}\nSignature=adhoc`, "com.chatmark.desktop"));
  assert.throws(() => checkSignature(details.replace("TEAM", "not set"), "com.chatmark.desktop"));
  assert.throws(() => checkSignature(details, "com.other.app"));
});
