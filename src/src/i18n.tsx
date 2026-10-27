import { createContext, useContext, useEffect, useMemo, type ReactNode } from "react";
import russian from "./locales/ru.json";

export type Language = "system" | "en" | "ru";
export type Locale = "en" | "ru";
type Parameters = Record<string,string|number|boolean|null|undefined>;
const translations:Record<string,string> = russian;
const Context = createContext<Locale>("en");
const statusPatterns:Array<[RegExp,string,string[]]> = [
  [/^Preparing article… · (\d+) characters$/,"Preparing article… · {count} characters",["count"]],
  [/^Preparing tool call… · (\d+) characters$/,"Preparing tool call… · {count} characters",["count"]],
  [/^Restoring connection · (\d+)\/(\d+) · retrying in (\d+)s$/,"Restoring connection · {attempt}/{total} · retrying in {seconds}s",["attempt","total","seconds"]],
  [/^Correcting tool-call format · (\d+)\/(\d+)$/,"Correcting tool-call format · {attempt}/{total}",["attempt","total"]],
  [/^Shortcut conflict: (.+) and (.+)\. Disable or change one assignment first\.$/,"Shortcut conflict: {first} and {second}. Disable or change one assignment first.",["first","second"]],
];

export function resolveLanguage(language: string | undefined, systemLanguage = typeof navigator === "undefined" ? "en" : navigator.language): Locale {
  return language === "ru" || (language === "system" && /^ru(?:-|$)/i.test(systemLanguage)) ? "ru" : "en";
}

export function translate(message:string,locale:Locale,parameters:Parameters = {}):string {
  if(locale==="ru"&&!Object.hasOwn(translations,message)){
    for(const [pattern,key,names] of statusPatterns){
      const match=message.match(pattern);
      if(match)return translate(key,locale,Object.fromEntries(names.map((name,index)=>[name,translate(match[index+1],locale)])));
    }
  }
  const text = locale === "ru" && Object.hasOwn(translations,message) ? translations[message] : message;
  return text.replace(/\{(\w+)\}/g,(placeholder,key)=>Object.hasOwn(parameters,key) ? String(parameters[key]??"") : placeholder);
}

export function translateDialog(message:string):string {
  return translate(message,typeof document!=="undefined"&&document.documentElement.lang==="ru"?"ru":"en");
}

export function useI18n(language?:string) {
  const inherited = useContext(Context);
  const locale = language === undefined ? inherited : resolveLanguage(language);
  return useMemo(()=>({locale,t:(message:string,parameters?:Parameters)=>translate(message,locale,parameters)}),[locale]);
}

export function I18nProvider({language,children}:{language:string;children:ReactNode}) {
  const locale=resolveLanguage(language);
  useEffect(()=>{document.documentElement.lang=locale;},[locale]);
  return <Context.Provider value={locale}>{children}</Context.Provider>;
}
