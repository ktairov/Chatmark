import { describe,expect,it } from "vitest";
import { appearanceDefaults,fontOptions,resolvedMode } from "./appearance";
import { actionAccentColor,themeOptions,themeVariables,themes } from "./themes";

const luminance=(hex:string)=>{
  const channels=hex.match(/[\da-f]{2}/gi)!.map(value=>parseInt(value,16)/255).map(value=>value<=0.04045?value/12.92:((value+0.055)/1.055)**2.4);
  return channels[0]*0.2126+channels[1]*0.7152+channels[2]*0.0722;
};
const contrast=(a:string,b:string)=>{
  const values=[luminance(a),luminance(b)].sort((left,right)=>right-left);
  return (values[0]+0.05)/(values[1]+0.05);
};

describe("appearance settings",()=>{
  it("keeps the six original Plainmark palettes",()=>{
    expect(themeOptions.map(theme=>theme.id)).toEqual(["solarized","gruvbox","catppuccin","ayu","nord","mariana"]);
    for(const theme of themeOptions){expect(theme.day).toHaveLength(4);expect(theme.night).toHaveLength(4)}
  });
  it("maps a palette to the Chatmark CSS contract",()=>{
    const variables=themeVariables("nord","dark") as Record<string,string>;
    expect(variables["--bg"]).toBe(themes.nord.dark.page);
    expect(variables["--accent"]).toBe(themes.nord.dark.accent);
    expect(variables["--heading"]).toBe(themes.nord.dark.heading);
    expect(variables.colorScheme).toBe("dark");
  });
  it("passes each palette's heading color to Markdown and assistant labels",()=>{
    for(const theme of Object.values(themes))for(const mode of ["light","dark"] as const){
      const variables=themeVariables(theme.id,mode) as Record<string,string>;
      expect(variables["--heading"]).toBe(theme[mode].heading);
    }
  });
  it("keeps text on primary controls readable in every palette",()=>{
    for(const theme of Object.values(themes))for(const mode of ["light","dark"] as const){
      const variables=themeVariables(theme.id,mode) as Record<string,string>;
      expect(variables["--on-accent"]).toBe("#ffffff");
      expect(variables["--action-accent"]).toBe(actionAccentColor(theme[mode].accent));
      expect(contrast(variables["--action-accent"],variables["--on-accent"])).toBeGreaterThanOrEqual(4.5);
    }
  });
  it("darkens a light blue button while retaining the theme accent elsewhere",()=>{
    const variables=themeVariables("catppuccin","dark") as Record<string,string>;
    expect(variables["--accent"]).toBe(themes.catppuccin.dark.accent);
    expect(variables["--action-accent"]).not.toBe(variables["--accent"]);
    expect(contrast(variables["--action-accent"],"#ffffff")).toBeGreaterThanOrEqual(4.5);
  });
  it("preserves Plainmark font choices and defaults",()=>{
    expect(fontOptions.map(font=>font.id)).toEqual(["system","humanist","serif","mono"]);
    expect(appearanceDefaults.day_theme).toBe("ayu");
    expect(appearanceDefaults.night_theme).toBe("mariana");
    expect(resolvedMode("system",true)).toBe("dark");
  });
  it("keeps every syntax token readable against its code background",()=>{
    for(const theme of Object.values(themes))for(const mode of ["light","dark"] as const){
      const variables=themeVariables(theme.id,mode) as Record<string,string>;
      for(const token of ["keyword","string","number","function","comment","text"]){
        expect(contrast(variables[`--syntax-${token}`],variables["--code"]),`${theme.id} ${mode} ${token}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
