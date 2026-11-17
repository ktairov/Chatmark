import { execFile } from "node:child_process";
import { promisify } from "node:util";

const execute = promisify(execFile);

export function chooseSigningIdentity(output, requested) {
  const identities = [...output.matchAll(/\b([A-Fa-f0-9]{40})\s+"([^"]+)"/g)]
    .map(([, fingerprint, name]) => ({ fingerprint, name }));
  if (requested) {
    const matches = identities.filter(value => value.fingerprint.toLowerCase() === requested.toLowerCase() || value.name === requested);
    if (matches.length === 1) return matches[0].fingerprint;
    throw new Error("APPLE_SIGNING_IDENTITY must identify exactly one available signing certificate; ad-hoc signing is not supported by this build command.");
  }
  for (const prefix of ["Developer ID Application:", "Apple Development:", "Apple Distribution:"]) {
    const matches = identities.filter(value => value.name.startsWith(prefix));
    if (matches.length === 1) return matches[0].fingerprint;
    if (matches.length > 1) break;
  }
  throw new Error("Choose an available certificate with APPLE_SIGNING_IDENTITY. A stable signature is required for the macOS scheduler. Use tauri dev for unsigned development.");
}

export async function signingIdentity() {
  if (process.platform !== "darwin") return undefined;
  const { stdout } = await execute("security", ["find-identity", "-v", "-p", "codesigning"]);
  return chooseSigningIdentity(stdout, process.env.APPLE_SIGNING_IDENTITY);
}

export function checkSignature(details, identifier) {
  if (/Signature=adhoc|TeamIdentifier=not set/.test(details)
      || !/^TeamIdentifier=\S+$/m.test(details)
      || !details.split("\n").includes(`Identifier=${identifier}`)) {
    throw new Error("Built application has an unsigned, ad-hoc, or unexpected code identity; refusing to report a successful scheduler build.");
  }
}

export async function verifyBundle(bundle, identifier) {
  if (process.platform !== "darwin") return;
  await execute("codesign", ["--verify", "--deep", "--strict", bundle]);
  const { stderr } = await execute("codesign", ["--display", "--verbose=4", bundle]);
  checkSignature(stderr, identifier);
}
