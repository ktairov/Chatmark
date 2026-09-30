import type { CSSProperties } from "react";
import type { AppSettings } from "./model";
import { themeVariables,type ThemeId,type ThemeMode } from "./themes";

export type ColorMode="system"|"light"|"dark";
export type FontId="system"|"humanist"|"serif"|"mono";
export const fontOptions:Array<{id:FontId;label:string;stack:string}>=[
  {id:"system",label:"System",stack:"Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif"},
  {id:"humanist",label:"Humanist",stack:"'Avenir Next', Avenir, 'Segoe UI', sans-serif"},
  {id:"serif",label:"Serif",stack:"Charter, 'Iowan Old Style', Georgia, serif"},
  {id:"mono",label:"Monospace",stack:"ui-monospace, SFMono-Regular, Menlo, Consolas, monospace"},
];
export const appearanceDefaults={color_mode:"system" as ColorMode,day_theme:"ayu" as ThemeId,night_theme:"mariana" as ThemeId,ui_font:"system" as FontId,reading_font:"system" as FontId,sidebar_font_size:13,content_font_size:16,content_width:860};
export const fontStack=(id:string)=>fontOptions.find(option=>option.id===id)?.stack||fontOptions[0].stack;
export const resolvedMode=(mode:string,systemDark:boolean):ThemeMode=>mode==="system"?(systemDark?"dark":"light"):mode==="dark"?"dark":"light";
export function appearanceVariables(settings:AppSettings,systemDark:boolean):CSSProperties{
  const mode=resolvedMode(settings.color_mode,systemDark);const theme=(mode==="dark"?settings.night_theme:settings.day_theme) as ThemeId;
  return {...themeVariables(theme,mode),"--font-ui":fontStack(settings.ui_font),"--font-reading":fontStack(settings.reading_font),"--sidebar-font-size":`${settings.sidebar_font_size}px`,"--content-font-size":`${settings.content_font_size}px`,"--content-width":`${settings.content_width}px`} as CSSProperties;
}
