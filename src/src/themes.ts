import type { CSSProperties } from "react";

export type ThemeId="solarized"|"gruvbox"|"catppuccin"|"ayu"|"nord"|"mariana";
export type ThemeMode="light"|"dark";
type Palette={page:string;control:string;code:string;text:string;textSecondary:string;muted:string;border:string;accent:string;accentSoft:string;selected:string;heading:string;warning:string;danger:string};
type Theme={id:ThemeId;label:string;light:Palette;dark:Palette};

export const themes:Record<ThemeId,Theme>={
  solarized:{id:"solarized",label:"Solarized",light:{page:"#fdf6e3",control:"#eee8d5",code:"#eee8d5",text:"#586e75",textSecondary:"#657b83",muted:"#839496",border:"#d8d0b8",accent:"#268bd2",accentSoft:"#d8e4df",selected:"#e5dfca",heading:"#9a7400",warning:"#b66b12",danger:"#c73b38"},dark:{page:"#002b36",control:"#073642",code:"#073642",text:"#93a1a1",textSecondary:"#839496",muted:"#657b83",border:"#31515a",accent:"#2aa198",accentSoft:"#073f49",selected:"#0b414d",heading:"#d4a900",warning:"#e18a3a",danger:"#ee6b68"}},
  gruvbox:{id:"gruvbox",label:"Gruvbox",light:{page:"#fbf1c7",control:"#ebdbb2",code:"#ebdbb2",text:"#3c3836",textSecondary:"#504945",muted:"#7c6f64",border:"#d5c4a1",accent:"#458588",accentSoft:"#d9d7b0",selected:"#e4d5aa",heading:"#a45a00",warning:"#b57614",danger:"#af3a03"},dark:{page:"#282828",control:"#3c3836",code:"#32302f",text:"#ebdbb2",textSecondary:"#d5c4a1",muted:"#a89984",border:"#504945",accent:"#83a598",accentSoft:"#3c4844",selected:"#45403c",heading:"#fabd2f",warning:"#fe8019",danger:"#fb4934"}},
  catppuccin:{id:"catppuccin",label:"Catppuccin",light:{page:"#eff1f5",control:"#e6e9ef",code:"#dce0e8",text:"#4c4f69",textSecondary:"#5c5f77",muted:"#8c8fa1",border:"#bcc0cc",accent:"#1e66f5",accentSoft:"#d9e2f7",selected:"#dce1eb",heading:"#8839ef",warning:"#df8e1d",danger:"#d20f39"},dark:{page:"#1e1e2e",control:"#313244",code:"#181825",text:"#cdd6f4",textSecondary:"#bac2de",muted:"#7f849c",border:"#45475a",accent:"#89b4fa",accentSoft:"#313b55",selected:"#383a50",heading:"#cba6f7",warning:"#f9e2af",danger:"#f38ba8"}},
  ayu:{id:"ayu",label:"Ayu",light:{page:"#fafafa",control:"#f0f0f0",code:"#eef1f4",text:"#5c6166",textSecondary:"#70757b",muted:"#92979d",border:"#d7d9dc",accent:"#d97817",accentSoft:"#fae5ca",selected:"#e7ebee",heading:"#d04f58",warning:"#d97817",danger:"#d95757"},dark:{page:"#212733",control:"#343f4c",code:"#1f2430",text:"#d9d7ce",textSecondary:"#cccac2",muted:"#77808f",border:"#475363",accent:"#ffcc66",accentSoft:"#494636",selected:"#3a4654",heading:"#ffcc66",warning:"#ffae57",danger:"#f07178"}},
  nord:{id:"nord",label:"Nord",light:{page:"#eceff4",control:"#e5e9f0",code:"#dfe4ec",text:"#2e3440",textSecondary:"#3b4252",muted:"#7b879d",border:"#c5ccd8",accent:"#5e81ac",accentSoft:"#d6e0eb",selected:"#d8dee9",heading:"#5e81ac",warning:"#b7833d",danger:"#b84f5f"},dark:{page:"#2e3440",control:"#3b4252",code:"#272c36",text:"#eceff4",textSecondary:"#d8dee9",muted:"#8f9aaf",border:"#4c566a",accent:"#88c0d0",accentSoft:"#3b4d5c",selected:"#424b5c",heading:"#88c0d0",warning:"#ebcb8b",danger:"#bf616a"}},
  mariana:{id:"mariana",label:"Mariana",light:{page:"#f7f8fa",control:"#e9edf2",code:"#e4e9ee",text:"#303841",textSecondary:"#46525c",muted:"#7a8793",border:"#c7d0d9",accent:"#527a9e",accentSoft:"#d9e4ed",selected:"#dfe5eb",heading:"#a45534",warning:"#b8782e",danger:"#b84e57"},dark:{page:"#303841",control:"#3b4652",code:"#27313a",text:"#d8dee9",textSecondary:"#b9c0ca",muted:"#8995a3",border:"#4f5b66",accent:"#f9ae58",accentSoft:"#4a4d4c",selected:"#424d59",heading:"#f9ae58",warning:"#fac863",danger:"#ec5f67"}},
};

export const themeOptions=Object.values(themes).map(theme=>({id:theme.id,label:theme.label,day:[theme.light.page,theme.light.control,theme.light.text,theme.light.accent],night:[theme.dark.page,theme.dark.control,theme.dark.text,theme.dark.accent]}));

type SyntaxPalette={keyword:string;string:string;number:string;function:string;comment:string};
const syntaxPalettes:Record<ThemeId,Record<ThemeMode,SyntaxPalette>>={
  solarized:{light:{keyword:"#859900",string:"#2aa198",number:"#d33682",function:"#268bd2",comment:"#657b83"},dark:{keyword:"#859900",string:"#2aa198",number:"#d33682",function:"#268bd2",comment:"#839496"}},
  gruvbox:{light:{keyword:"#9d0006",string:"#79740e",number:"#8f3f71",function:"#076678",comment:"#665c54"},dark:{keyword:"#fb4934",string:"#b8bb26",number:"#d3869b",function:"#83a598",comment:"#a89984"}},
  catppuccin:{light:{keyword:"#8839ef",string:"#40a02b",number:"#fe640b",function:"#1e66f5",comment:"#6c6f85"},dark:{keyword:"#cba6f7",string:"#a6e3a1",number:"#fab387",function:"#89b4fa",comment:"#7f849c"}},
  ayu:{light:{keyword:"#a37acc",string:"#86b300",number:"#ff6f00",function:"#005f99",comment:"#6a737d"},dark:{keyword:"#ffa759",string:"#bae67e",number:"#d4bfff",function:"#73d0ff",comment:"#8595a8"}},
  nord:{light:{keyword:"#5e81ac",string:"#416d3b",number:"#82537b",function:"#397a91",comment:"#5f6b7b"},dark:{keyword:"#81a1c1",string:"#a3be8c",number:"#b48ead",function:"#88c0d0",comment:"#8f9aaf"}},
  mariana:{light:{keyword:"#8c4a94",string:"#397245",number:"#99540e",function:"#326f90",comment:"#65717c"},dark:{keyword:"#c695c6",string:"#99c794",number:"#f9ae58",function:"#66ccff",comment:"#8995a3"}},
};

function relativeLuminance(hex:string):number{
  const channels=hex.match(/[\da-f]{2}/gi)?.map(value=>parseInt(value,16)/255)||[];
  const linear=channels.map(value=>value<=0.04045?value/12.92:((value+0.055)/1.055)**2.4);
  return 0.2126*linear[0]+0.7152*linear[1]+0.0722*linear[2];
}

function readableSyntaxColor(color:string,background:string,text:string):string{
  const backgroundLuminance=relativeLuminance(background);
  const contrast=(value:string)=>{
    const luminance=relativeLuminance(value);
    return (Math.max(luminance,backgroundLuminance)+0.05)/(Math.min(luminance,backgroundLuminance)+0.05);
  };
  if(contrast(color)>=4.5)return color;
  const channels=(value:string)=>value.match(/[\da-f]{2}/gi)!.map(value=>parseInt(value,16));
  const destination=contrast(text)>=4.5?text:contrast("#000000")>=contrast("#ffffff")?"#000000":"#ffffff";
  const original=channels(color),target=channels(destination);
  const mix=(amount:number)=>`#${original.map((channel,index)=>Math.round(channel+(target[index]-channel)*amount).toString(16).padStart(2,"0")).join("")}`;
  let low=0,high=1;
  for(let step=0;step<16;step++){
    const middle=(low+high)/2;
    if(contrast(mix(middle))>=4.5)high=middle;else low=middle;
  }
  return mix(high);
}

export function actionAccentColor(accent:string):string{
  if(1.05/(relativeLuminance(accent)+0.05)>=4.5)return accent;
  const channels=accent.match(/[\da-f]{2}/gi)?.map(value=>parseInt(value,16))||[0,0,0];
  let low=0,high=1;
  for(let step=0;step<16;step++){
    const middle=(low+high)/2;
    const candidate=`#${channels.map(value=>Math.floor(value*middle).toString(16).padStart(2,"0")).join("")}`;
    if(1.05/(relativeLuminance(candidate)+0.05)>=4.5)low=middle;else high=middle;
  }
  return `#${channels.map(value=>Math.floor(value*low).toString(16).padStart(2,"0")).join("")}`;
}

export function themeVariables(id:ThemeId,mode:ThemeMode):CSSProperties{
  const resolvedId=themes[id]?id:mode==="dark"?"mariana":"ayu";
  const value=themes[resolvedId][mode];
  const syntax=Object.fromEntries(Object.entries({...syntaxPalettes[resolvedId][mode],text:value.text}).map(([name,color])=>[`--syntax-${name}`,readableSyntaxColor(color,value.code,value.text)]));
  return {"colorScheme":mode,"--bg":value.page,"--sidebar":value.control,"--panel":value.control,"--field":value.code,"--hover":value.accentSoft,"--selected":value.selected,"--line":value.border,"--line-strong":value.border,"--text":value.text,"--text-soft":value.textSecondary,"--muted":value.muted,"--accent":value.accent,"--action-accent":actionAccentColor(value.accent),"--on-accent":"#ffffff","--accent-soft":value.accentSoft,"--assistant":value.selected,"--assistant-text":value.text,"--heading":value.heading,"--gold":value.heading,"--gold-soft":value.accentSoft,"--danger":value.danger,"--code":value.code,...syntax} as CSSProperties;
}
