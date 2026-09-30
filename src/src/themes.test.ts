import { describe,expect,it } from "vitest";
import { appearanceDefaults,fontOptions,resolvedMode } from "./appearance";
import { themeOptions,themeVariables,themes } from "./themes";

describe("appearance settings",()=>{
  it("keeps the six original Plainmark palettes",()=>{
    expect(themeOptions.map(theme=>theme.id)).toEqual(["solarized","gruvbox","catppuccin","ayu","nord","mariana"]);
    for(const theme of themeOptions){expect(theme.day).toHaveLength(4);expect(theme.night).toHaveLength(4)}
  });
  it("maps a palette to the Chatmark CSS contract",()=>{
    const variables=themeVariables("nord","dark") as Record<string,string>;
    expect(variables["--bg"]).toBe(themes.nord.dark.page);
    expect(variables["--accent"]).toBe(themes.nord.dark.accent);
    expect(variables.colorScheme).toBe("dark");
  });
  it("preserves Plainmark font choices and defaults",()=>{
    expect(fontOptions.map(font=>font.id)).toEqual(["system","humanist","serif","mono"]);
    expect(appearanceDefaults.day_theme).toBe("ayu");
    expect(appearanceDefaults.night_theme).toBe("mariana");
    expect(resolvedMode("system",true)).toBe("dark");
  });
});
